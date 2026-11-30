package booking

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/gofrs/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"booking/internal/domain/entity"
	"booking/internal/domain/vo"
	app "booking/internal/pkg/bookingerror"
	"booking/internal/pkg/transaction/wrapper"
)

type databaseFake struct{ wrapper.Executor }

func (d databaseFake) Pool(context.Context) wrapper.Executor {
	return d.Executor
}

type executorFake struct {
	wrapper.Executor
	tag  string
	err  error
	args []any
}

func (e *executorFake) Exec(_ context.Context, _ string, args ...any) (pgconn.CommandTag, error) {
	e.args = args
	return pgconn.NewCommandTag(e.tag), e.err
}

func TestCreate(t *testing.T) {
	at := time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC)
	period, _ := vo.NewPeriod(at, at.Add(12*time.Hour))
	b := entity.With(uuid.Must(uuid.NewV4()),
		entity.WithPeriod(period),
		entity.WithRoomID(1),
		entity.WithRoomNumber("101"),
		entity.WithRoomType("Standard"))
	for _, tc := range []struct {
		name string
		tag  string
		err  error
		code app.Code
		raw  bool
	}{
		{
			name: "one booking",
			tag:  "INSERT 0 1",
		},
		{
			name: "duplicate key",
			tag:  "INSERT 0 0",
			code: app.Conflict,
		},
		{
			name: "unexpected count",
			tag:  "INSERT 0 2",
			code: app.Internal,
		},
		{
			name: "room overlap",
			err: &pgconn.PgError{
				Code:           "23P01",
				ConstraintName: "bookings_room_period_excl",
			},
			code: app.FailedPrecondition,
		},
		{
			name: "different constraint",
			err: &pgconn.PgError{
				Code:           "23P01",
				ConstraintName: "other",
			},
			raw: true,
		},
		{
			name: "concurrent insert deadlock",
			err:  &pgconn.PgError{Code: "40P01"},
			code: app.Conflict,
		},
		{
			name: "database failure",
			err:  errors.New("connection lost"),
			raw:  true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			executor := &executorFake{
				tag: tc.tag,
				err: tc.err,
			}
			err := New(databaseFake{executor}).Create(context.Background(), b, uuid.Must(uuid.NewV4()))
			switch {
			case tc.raw:
				if err != tc.err {
					t.Fatalf("lost cause: %v", err)
				}
			case tc.code != 0:
				if !app.IsCode(err, tc.code) {
					t.Fatalf("code=%v err=%v", tc.code, err)
				}
			default:
				if err != nil {
					t.Fatal(err)
				}
			}
			if len(executor.args) != 13 || executor.args[3] != period.Start() || executor.args[4] != period.End() || executor.args[2] != int64(1) || executor.args[11] != "101" || executor.args[12] != "Standard" {
				t.Fatal("wrong booking period")
			}
		})
	}
}

func TestListVersionPostgres(t *testing.T) {
	dsn := os.Getenv("BOOKING_TEST_DSN")
	if dsn == "" {
		t.Skip("set BOOKING_TEST_DSN to a migrated PostgreSQL")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	tx, err := pool.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = tx.Rollback(context.Background())
	})
	store := New(databaseFake{tx})
	guest := uuid.Must(uuid.NewV4())
	var zero int64
	empty, err := store.List(ctx, guest)
	require.NoError(t, err)
	require.Equal(t, zero, empty.Version.Current())
	require.NotNil(t, empty.Bookings)
	require.Empty(t, empty.Bookings)

	at := time.Now().UTC().Truncate(time.Microsecond)
	period, err := vo.NewPeriod(at, at.Add(24*time.Hour))
	require.NoError(t, err)
	room := at.UnixNano()
	book, err := entity.NewBooking(uuid.Must(uuid.NewV4()), guest, room, uuid.Must(uuid.NewV4()), period, at)
	require.NoError(t, err)
	key := uuid.Must(uuid.NewV4())
	require.NoError(t, store.Create(ctx, book, key))

	legacy, err := store.List(ctx, guest)
	require.NoError(t, err)
	require.Len(t, legacy.Bookings, 1)
	single, err := store.Get(ctx, book.ID())
	require.NoError(t, err)
	require.Equal(t, book, single)
	require.Equal(t, single, legacy.Bookings[0])

	one, err := store.UpdateBookingsVersion(ctx, guest)
	require.NoError(t, err)
	require.EqualValues(t, 1, one)
	current, err := store.List(ctx, guest)
	require.NoError(t, err)
	require.Equal(t, one, current.Version.Current())
	require.Len(t, current.Bookings, 1)
	require.Equal(t, single, current.Bookings[0])

	_, err = tx.Exec(ctx, "delete from public.bookings where guest_id = $1", guest)
	require.NoError(t, err)
	two, err := store.UpdateBookingsVersion(ctx, guest)
	require.NoError(t, err)
	require.EqualValues(t, 2, two)
	list, err := store.List(ctx, guest)
	require.NoError(t, err)
	require.Equal(t, two, list.Version.Current())
	require.Empty(t, list.Bookings)
}
