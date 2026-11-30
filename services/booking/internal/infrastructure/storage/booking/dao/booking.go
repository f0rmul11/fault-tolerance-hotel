package dao

import (
	"time"

	"github.com/gofrs/uuid"

	"booking/internal/domain/entity"
	"booking/internal/domain/vo"
	app "booking/internal/pkg/bookingerror"
	"booking/internal/pkg/xo"
)

type Booking struct {
	xo.Booking
}

func (row Booking) ConvertTo() (*entity.Booking, error) {
	period, err := vo.NewPeriod(row.StartsAt, row.EndsAt)
	if err != nil {
		return nil, app.NewInternalError("Некорректный период брони в хранилище", err)
	}
	return entity.With(row.ID,
		entity.WithRoomID(row.RoomID),
		entity.WithRoomNumber(row.RoomNumber.String),
		entity.WithRoomType(row.RoomType.String),
		entity.WithPeriod(period),
		entity.WithCreatedAt(row.CreatedAt.Time),
		entity.WithGuestID(row.GuestID.UUID),
		entity.WithRequestID(row.RequestID.UUID),
		entity.WithStatus(entity.Status(row.Status.String)),
		entity.WithVersion(int(row.Version.Int64)),
		entity.WithUpdatedAt(row.UpdatedAt.Time),
	), nil
}

// ListBooking — строка брони из JSON-агрегата PostgreSQL.
type ListBooking struct {
	ID         uuid.UUID `json:"id"`
	GuestID    uuid.UUID `json:"guest_id"`
	RoomID     int64     `json:"room_id"`
	RoomNumber string    `json:"room_number"`
	RoomType   string    `json:"room_type"`
	StartsAt   time.Time `json:"starts_at"`
	EndsAt     time.Time `json:"ends_at"`
	RequestID  uuid.UUID `json:"request_id"`
	Status     string    `json:"status"`
	Version    int64     `json:"version"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func (row ListBooking) ConvertTo() (*entity.Booking, error) {
	period, err := vo.NewPeriod(row.StartsAt, row.EndsAt)
	if err != nil {
		return nil, app.NewInternalError("Некорректный период брони в хранилище", err)
	}
	return entity.With(row.ID,
		entity.WithRoomID(row.RoomID),
		entity.WithRoomNumber(row.RoomNumber),
		entity.WithRoomType(row.RoomType),
		entity.WithPeriod(period),
		entity.WithCreatedAt(row.CreatedAt),
		entity.WithGuestID(row.GuestID),
		entity.WithRequestID(row.RequestID),
		entity.WithStatus(entity.Status(row.Status)),
		entity.WithVersion(int(row.Version)),
		entity.WithUpdatedAt(row.UpdatedAt),
	), nil
}
