package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

const defaultPort = 8765

// Config is saved as kuku-data/config.json.
type Config struct {
	GroupJID  string `json:"group_jid"`
	GroupName string `json:"group_name"`
	Secret    string `json:"secret"` // random part of the ChatGPT link
	Port      int    `json:"port"`

	path string
}

func LoadConfig(dataDir string) (*Config, error) {
	c := &Config{path: filepath.Join(dataDir, "config.json")}
	b, err := os.ReadFile(c.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		if err := json.Unmarshal(b, c); err != nil {
			return nil, errors.New("kuku-data/config.json is damaged: " + err.Error())
		}
	}
	changed := false
	if c.Secret == "" {
		c.Secret = newSecret()
		changed = true
	}
	if c.Port == 0 {
		c.Port = defaultPort
		changed = true
	}
	if changed {
		return c, c.Save()
	}
	return c, nil
}

func (c *Config) Save() error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

func newSecret() string {
	b := make([]byte, 24) // 192 bits: impossible to guess
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
