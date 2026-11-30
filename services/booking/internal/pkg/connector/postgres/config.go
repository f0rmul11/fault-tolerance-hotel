package postgres

import (
	"fmt"
	"time"
)

type Config struct {
	MaxConnections     int32         `yaml:"max_connections"`
	MinConnections     int32         `yaml:"min_connections"`
	MaxIdleConnections int32         `yaml:"max_idle_connections"`
	MaxConnLifetime    time.Duration `yaml:"max_conn_lifetime"`
}

// Validate проверяет границы параметров пула без создания соединений.
func (p Config) Validate() error {
	if p.MaxConnections < 1 {
		return fmt.Errorf("максимальное число соединений PostgreSQL должно быть положительным")
	}
	if p.MinConnections < 0 || p.MinConnections > p.MaxConnections {
		return fmt.Errorf("минимальное число соединений PostgreSQL должно быть от 0 до максимального")
	}
	if p.MaxIdleConnections < 0 || p.MaxIdleConnections > p.MaxConnections {
		return fmt.Errorf("число свободных соединений PostgreSQL должно быть от 0 до максимального")
	}
	if p.MaxConnLifetime <= 0 {
		return fmt.Errorf("срок жизни соединения PostgreSQL должен быть положительным")
	}
	return nil
}
