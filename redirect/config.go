package redirect

import (
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Config is the host-supplied configuration for a redirect [Module]. The
// module logs nothing -- every failure comes back as an error for the caller
// to log at its boundary -- so it takes no logger.
type Config struct {
	// DB is the host's pool. The module never opens its own connection.
	DB *pgxpool.Pool

	// AutoMigrate runs the embedded migrations during [New].
	AutoMigrate bool
}

func (c *Config) validate() error {
	if c.DB == nil {
		return errors.New("redirect: Config.DB is required")
	}
	return nil
}
