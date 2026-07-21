package database

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestModelProfileActivationIsDatabaseBacked(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "models.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.Initialize(); err != nil {
		t.Fatal(err)
	}

	local := ModelProfile{Name: "Local", Kind: "tts", Role: "preset", Provider: "local", Model: "local-model"}
	dash := ModelProfile{Name: "Dash", Kind: "tts", Role: "preset", Provider: "dashscope", Model: "qwen3-tts-flash", APIURL: "https://example.com"}
	if err = db.CreateModelProfile(&local); err != nil {
		t.Fatal(err)
	}
	if err = db.CreateModelProfile(&dash); err != nil {
		t.Fatal(err)
	}
	if err = db.ActivateModelProfile(dash.ID); err != nil {
		t.Fatal(err)
	}

	rows, err := db.ListModelProfiles()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.ID == dash.ID && !row.Active {
			t.Fatal("Dash profile should be active")
		}
		if row.ID == local.ID && row.Active {
			t.Fatal("local profile should be inactive")
		}
	}
	if err = db.DeleteModelProfile(dash.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("deleting active model should conflict, got %v", err)
	}
}
