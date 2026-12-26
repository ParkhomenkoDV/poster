package manager

import (
	"poster/internal/config"
	"time"
)

type Manager struct {
	Birthdate time.Time
	config.Config
}

func New(cfg config.Config) Manager {
	return Manager{
		Birthdate: time.Now(),
		Config:    cfg,
	}
}
