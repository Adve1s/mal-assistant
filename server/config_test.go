package main

import "testing"

func TestLoadConfig(t *testing.T) {
	tests := []struct {
		name, listenAddr, want string
		wantErr                bool
	}{
		{name: "default", want: ":8080"},
		{name: "set", listenAddr: "127.0.0.1:9000", want: "127.0.0.1:9000"},
		{name: "port without colon", listenAddr: "9000", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := loadConfig(func(key string) string {
				return map[string]string{"LISTEN_ADDR": tt.listenAddr}[key]
			})
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, want error: %v", err, tt.wantErr)
			}
			if cfg.listenAddr != tt.want {
				t.Errorf("listenAddr = %q, want %q", cfg.listenAddr, tt.want)
			}
		})
	}
}
