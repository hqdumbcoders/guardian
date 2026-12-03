package config

import (
	"errors"
	"os"
)

type Config struct {
	GladosURL         string
	ErdtreeURL        string
	AccessTokenSecret string
}

func LoadConfig() (Config, error) {
	var conf Config
	conf.GladosURL = os.Getenv("GLADOS_URL")
	conf.ErdtreeURL = os.Getenv("ERDTREE_URL")
	conf.AccessTokenSecret = os.Getenv("ACCESS_TOKEN_SECRET")

	if conf.GladosURL == "" {
		return Config{}, errors.New("GLADOS_URL is empty")
	}

	if conf.ErdtreeURL == "" {
		return Config{}, errors.New("ERDTREE_URL is empty")
	}

	if conf.AccessTokenSecret == "" {
		return Config{}, errors.New("ACCESS_TOKEN_SECRET is empty")
	}

	return conf, nil
}
