package main

import (
	"context"
	"errors"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestExitStatus(t *testing.T) {
	tests := []struct {
		name  string
		cause error
		code  int
		want  int
	}{
		{"success", nil, 0, 0},
		{"failure", nil, 1, 1},
		{"usage", nil, 2, 2},
		{"cancelled for another reason", context.Canceled, 1, 1},
		{"interrupted", signalError{syscall.SIGINT}, 1, 130},
		{"terminated", signalError{syscall.SIGTERM}, 1, 143},
		{"finished despite signal", signalError{syscall.SIGTERM}, 0, 0},
		{"wrapped", errors.Join(errors.New("x"), signalError{syscall.SIGINT}), 1, 130},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, exitStatus(tt.cause, tt.code))
		})
	}
}
