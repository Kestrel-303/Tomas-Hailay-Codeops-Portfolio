package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
)

// config is every setting the server reads from the environment. Nothing
// else in the program calls os.Getenv.
type config struct {
	Port              string
	Env               string
	JWTSecret         []byte
	AccessTTL         time.Duration
	RefreshTTL        time.Duration
	CORSOrigins       []string
	RateRPS           float64
	RateBurst         int
	AuthPerMinute     int
	MaxBodyBytes      int64
	LogLevel          slog.Level
	SeedDemo          bool
	BcryptCost        int
	DeliveryFeeSantim int64
}

func (c config) production() bool { return c.Env == "production" }

// loadConfig reads and checks the environment. It returns warnings for
// settings that are fine in development but worth knowing about.
func loadConfig(getenv func(string) string) (config, []string, error) {
	var (
		c    config
		errs []string
		warn []string
	)
	str := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}
	num := func(key string, def, min, max int64) int64 {
		raw := str(key, "")
		if raw == "" {
			return def
		}
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v < min || v > max {
			errs = append(errs, fmt.Sprintf("%s must be a whole number between %d and %d", key, min, max))
			return def
		}
		return v
	}
	dur := func(key string, def, min time.Duration) time.Duration {
		raw := str(key, "")
		if raw == "" {
			return def
		}
		v, err := time.ParseDuration(raw)
		if err != nil || v < min {
			errs = append(errs, fmt.Sprintf("%s must be a duration of at least %s", key, min))
			return def
		}
		return v
	}

	c.Env = str("APP_ENV", "development")
	if c.Env != "development" && c.Env != "production" {
		errs = append(errs, "APP_ENV must be development or production")
	}
	c.Port = str("PORT", "8080")
	if p, err := strconv.Atoi(c.Port); err != nil || p < 0 || p > 65535 {
		errs = append(errs, "PORT must be between 0 (any free port) and 65535")
	}

	secret := getenv("JWT_SECRET")
	switch {
	case secret == "" && c.Env == "production":
		errs = append(errs, "JWT_SECRET is required in production")
	case secret == "":
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			return c, nil, err
		}
		c.JWTSecret = b
		warn = append(warn, "JWT_SECRET not set: using a random secret, tokens die on restart")
	case len(secret) < 32:
		errs = append(errs, "JWT_SECRET must be at least 32 characters")
	default:
		c.JWTSecret = []byte(secret)
	}

	c.AccessTTL = dur("ACCESS_TOKEN_TTL", 15*time.Minute, time.Minute)
	c.RefreshTTL = dur("REFRESH_TOKEN_TTL", 7*24*time.Hour, time.Hour)
	if c.RefreshTTL <= c.AccessTTL {
		errs = append(errs, "REFRESH_TOKEN_TTL must be longer than ACCESS_TOKEN_TTL")
	}

	for _, o := range strings.Split(str("CORS_ALLOWED_ORIGINS", "http://localhost:3000"), ",") {
		o = strings.TrimRight(strings.TrimSpace(o), "/")
		if o == "" {
			continue
		}
		if o == "*" {
			errs = append(errs, "CORS_ALLOWED_ORIGINS cannot be *; list the front-end origins")
			continue
		}
		if !strings.HasPrefix(o, "http://") && !strings.HasPrefix(o, "https://") {
			errs = append(errs, fmt.Sprintf("CORS origin %q must start with http:// or https://", o))
			continue
		}
		c.CORSOrigins = append(c.CORSOrigins, o)
	}

	rps, err := strconv.ParseFloat(str("RATE_LIMIT_RPS", "10"), 64)
	if err != nil || rps <= 0 || rps > 1000 {
		errs = append(errs, "RATE_LIMIT_RPS must be a number above 0 and at most 1000")
	}
	c.RateRPS = rps
	c.RateBurst = int(num("RATE_LIMIT_BURST", 20, 1, 10000))
	c.AuthPerMinute = int(num("AUTH_RATE_LIMIT_PER_MIN", 10, 1, 1000))
	c.MaxBodyBytes = num("MAX_BODY_BYTES", 1<<20, 1024, 10<<20)
	c.BcryptCost = int(num("BCRYPT_COST", 12, 4, 14))
	if c.production() && c.BcryptCost < 10 {
		errs = append(errs, "BCRYPT_COST must be at least 10 in production")
	}
	c.DeliveryFeeSantim = num("DELIVERY_FEE_SANTIM", 3500, 0, 100000)

	if err := c.LogLevel.UnmarshalText([]byte(str("LOG_LEVEL", "info"))); err != nil {
		errs = append(errs, "LOG_LEVEL must be debug, info, warn or error")
	}

	seedDefault := "true"
	if c.production() {
		seedDefault = "false"
	}
	seed, err := strconv.ParseBool(str("SEED_DEMO_DATA", seedDefault))
	if err != nil {
		errs = append(errs, "SEED_DEMO_DATA must be true or false")
	}
	c.SeedDemo = seed
	if c.production() && c.SeedDemo {
		errs = append(errs, "SEED_DEMO_DATA cannot be true in production (demo accounts share one password)")
	}

	if len(errs) > 0 {
		return c, warn, errors.New("config: " + strings.Join(errs, "; "))
	}
	return c, warn, nil
}
