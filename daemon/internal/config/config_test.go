package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestStorePersistsAndRollsBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	id := s.Get().DeviceID
	if len(id) != 32 {
		t.Fatalf("device id %q", id)
	}

	err = s.Update(func(st *State) error {
		st.Profiles["u1"] = &Profile{UserID: "u1", Name: "Jasper", Token: "secret"}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Update(func(st *State) error {
		st.Profiles["u2"] = &Profile{UserID: "u2"}
		return errors.New("nope")
	})

	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", info.Mode())
	}
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	st := again.Get()
	if st.DeviceID != id || len(st.Profiles) != 1 || st.Profiles["u1"].Token != "secret" {
		t.Fatalf("reloaded state %+v", st)
	}

	// Mutating a copy must not change the store.
	st.Profiles["u1"].Token = "changed"
	if again.Get().Profiles["u1"].Token != "secret" {
		t.Fatal("Get returned shared state")
	}
}
