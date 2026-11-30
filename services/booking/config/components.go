package config

import (
	"time"

	"booking/internal/pkg/connector/postgres"
	"booking/internal/pkg/inbox"
	"booking/internal/pkg/outbox"
)

type GrpcServer struct {
	Port              int           `yaml:"port" env:"GRPC_PORT"`
	MaxConnectionIdle time.Duration `yaml:"max_connection_idle"`
	MaxConnectionAge  time.Duration `yaml:"max_connection_age"`
	Timeout           time.Duration `yaml:"timeout"`
	Time              time.Duration `yaml:"time"`
}

type HttpServer struct {
	Port      int `yaml:"port" env:"HTTP_PORT"`
	AdminPort int `yaml:"admin_port" env:"ADMIN_HTTP_PORT"`
}

type Graceful struct {
	Delay   time.Duration `yaml:"delay" env:"GRACEFUL_DELAY"`
	Timeout time.Duration `yaml:"timeout" env:"GRACEFUL_TIMEOUT"`
}

const BookingEventsTopic = "booking.events.v1"

type Postgres = postgres.Config

type Outbox struct {
	Limits outbox.Config            `yaml:"limits"`
	Topics map[string]OutboxHandler `yaml:"topics"`
}

type OutboxHandler struct {
	PartitionsCount int32  `yaml:"partitions_count"`
	BatchSize       int    `yaml:"batch_size"`
	Worker          Worker `yaml:"worker"`
}

type Worker struct {
	Interval    time.Duration `yaml:"interval"`
	Concurrency int           `yaml:"concurrency"`
}

const CheckinEventsTopic = "checkin.events.v1"

type Inbox struct {
	Config inbox.Config            `yaml:"config"`
	Topics map[string]InboxHandler `yaml:"topics"`
}
type InboxHandler struct {
	BatchSize int `yaml:"batch_size"`
}
