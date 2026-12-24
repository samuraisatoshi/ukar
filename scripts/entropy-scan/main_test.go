package main

import (
	"testing"
)

func TestValidateAddr(t *testing.T) {
	tests := []struct {
		name    string
		addr    string
		wantErr bool
	}{
		{
			name:    "loopback IP valid",
			addr:    "127.0.0.1:6583",
			wantErr: false,
		},
		{
			name:    "localhost valid",
			addr:    "localhost:6583",
			wantErr: false,
		},
		{
			name:    "external hostname rejected",
			addr:    "evil.com:80",
			wantErr: true,
		},
		{
			name:    "private non-loopback IP rejected",
			addr:    "192.168.1.1:6583",
			wantErr: true,
		},
		{
			name:    "missing port rejected",
			addr:    "invalid-no-port",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateAddr(tt.addr)
			if (err != nil) != tt.wantErr {
				t.Errorf("validateAddr(%q) error = %v, wantErr %v", tt.addr, err, tt.wantErr)
			}
		})
	}
}
