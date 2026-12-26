package config

import "time"

func timeDuration(sec int) time.Duration { return time.Duration(sec) * time.Second }
