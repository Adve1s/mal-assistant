package main

import (
	"testing"

	"github.com/Adve1s/mal-assistant/server/internal/mal"
)

func TestLoadConfig(t *testing.T) {
	const id = "test-client-id"
	tests := []struct {
		name    string
		env     map[string]string
		want    config
		wantErr bool
	}{
		{name: "defaults", env: map[string]string{"MAL_CLIENT_ID": id},
			want: config{":8080", id, mal.BaseURL, "catalogue.db"}},
		{name: "all set", env: map[string]string{"MAL_CLIENT_ID": id, "LISTEN_ADDR": "127.0.0.1:9000", "MAL_BASE_URL": "http://localhost:8081", "DATABASE_PATH": "/data/a.db"},
			want: config{"127.0.0.1:9000", id, "http://localhost:8081", "/data/a.db"}},
		{name: "port without colon", env: map[string]string{"MAL_CLIENT_ID": id, "LISTEN_ADDR": "9000"}, wantErr: true},
		{name: "no Client ID", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := loadConfig(func(key string) string { return tt.env[key] })
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, want error: %v", err, tt.wantErr)
			}
			if cfg != tt.want {
				t.Errorf("got %+v, want %+v", cfg, tt.want)
			}
		})
	}
}
