// Keework Framework 1.0.0 | LicenseRef-Keework-Framework-1.0 | KW-FW-502b65587b9e49fbad65fbd9

package main

import (
	"encoding/json"
	"testing"
)

func TestKeeworkOrigin(t *testing.T) {
	data, err := (&server{}).handle(request{Op: "framework.info"})
	if err != nil {
		t.Fatal(err)
	}
	var stamp struct{ Product, Release, SpkiSha256 string }
	raw, err := json.Marshal(data)
	if err != nil || json.Unmarshal(raw, &stamp) != nil || stamp.Product != "Keework Framework" || len(stamp.SpkiSha256) != 64 || stamp.Release == "" {
		t.Fatal("invalid framework provenance")
	}
}
