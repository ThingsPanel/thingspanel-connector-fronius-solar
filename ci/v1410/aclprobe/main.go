// Connection-only synthetic stock broker credential check. No publish/subscribe.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/eclipse/paho.mqtt.golang/packets"
	"os"
	"time"
)

func explicitlyDenied(err error) bool {
	return errors.Is(err, packets.ErrorRefusedNotAuthorised) || errors.Is(err, packets.ErrorRefusedBadUsernameOrPassword)
}

func main() {
	var f struct{ Username, Password, Mode string }
	if json.NewDecoder(os.Stdin).Decode(&f) != nil || f.Username == "" || (f.Mode != "valid" && f.Mode != "revoked") {
		os.Exit(1)
	}
	c := mqtt.NewClient(mqtt.NewClientOptions().AddBroker("tcp://127.0.0.1:58148").SetProtocolVersion(4).SetClientID(fmt.Sprintf("tp819-v001-fixture-probe-%d", time.Now().UnixNano())).SetUsername(f.Username).SetPassword(f.Password).SetAutoReconnect(false).SetConnectTimeout(5 * time.Second))
	t := c.Connect()
	if !t.WaitTimeout(7 * time.Second) {
		os.Exit(1)
	}
	if f.Mode == "valid" && t.Error() == nil {
		c.Disconnect(100)
		return
	}
	if f.Mode == "revoked" && explicitlyDenied(t.Error()) {
		return
	}
	if t.Error() == nil {
		c.Disconnect(100)
	}
	os.Exit(1) // network failure is not evidence of revocation
}
