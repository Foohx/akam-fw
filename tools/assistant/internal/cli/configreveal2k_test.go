//go:build akamtest

package cli_test

import "testing"

// A 2K: the stream password and the MQTT login chosen through the signed API are kept and shown.
func TestChosenPasswordsOfA2KAreKeptAndRevealed(t *testing.T) {
	e := newEnv(t)
	e.with2K(nil)
	r := e.run("broker.lan\n\nha\n"+pw2KMqtt+"\ny\n", "mqtt", "set")
	expectRC(t, r, 0)
	r = e.run("camuser\n"+pw2KAuth+"\n"+pw2KAuth+"\ny\n", "rtsp-auth", "set")
	expectRC(t, r, 0)
	notContains(t, r.out+r.err+e.logText(), pw2KAuth, pw2KMqtt)
	r = e.run("y\n", "config", "show", "--reveal")
	expectRC(t, r, 0)
	contains(t, r.out, "Video user:     camuser", "Video password: "+pw2KAuth, "MQTT broker:    broker.lan", "MQTT user:      ha", "MQTT password:  "+pw2KMqtt)
	notContains(t, e.logText(), pw2KAuth, pw2KMqtt)
}
