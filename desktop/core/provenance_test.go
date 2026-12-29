// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-9c0df23967f505be3dce5abe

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
