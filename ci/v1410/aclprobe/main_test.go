package main

import (
	"errors"
	"fmt"
	"github.com/eclipse/paho.mqtt.golang/packets"
	"testing"
)

func TestExplicitConnackOnly(t *testing.T) {
	for _, c := range []struct {
		err  error
		want bool
	}{{nil, false}, {errors.New("connection refused"), false}, {errors.New("timeout"), false}, {packets.ErrorRefusedNotAuthorised, true}, {packets.ErrorRefusedBadUsernameOrPassword, true}, {fmt.Errorf("wrapped: %w", packets.ErrorRefusedNotAuthorised), true}} {
		if explicitlyDenied(c.err) != c.want {
			t.Fatal("incorrect CONNACK denial classification")
		}
	}
}
