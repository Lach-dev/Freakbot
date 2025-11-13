package config

import (
	"encoding/json"
	"os"
)

type ServerConfig struct {
	GuildID     string `json:"guild_id"`
	MutedRoleID string `json:"muted_role_id"`
}

type DBConfig struct {
	User     string `json:"user"`
	Password string `json:"password"`
	Host     string `json:"host"`
	Port     string `json:"port"`
	Database string `json:"database"`
}

type DiscordConfig struct {
	Token        string `json:"token"`
	SRVChannelID string `json:"srv_channel_id"`
}
type Config struct {
	Servers []ServerConfig `json:"servers"`
	DB      DBConfig       `json:"DB"`
	Discord DiscordConfig  `json:"discord"`
}

func LoadConfig(filePath string) (*Config, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var config Config
	if err := json.NewDecoder(file).Decode(&config); err != nil {
		return nil, err
	}
	return &config, nil
}
