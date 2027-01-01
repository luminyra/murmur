package migrations_test

import (
	"testing"

	"github.com/luminyra/cask"
	"github.com/luminyra/murmur/internal/adapter/persistence/migrations"
)

// TestReleased fails when a migration changed that was released: deployed
// databases refuse it. Add those of a release here.
func TestReleased(t *testing.T) {
	released := []struct{ name, checksum string }{
		{"0001_init.sql", "226602693792a3000373d11d39b54eb3448cf45828a78788a495b41a45817cbc"},
		{"0002_takedowns.sql", "0250be3c1da05b4d1455067db35f1b791ea8839967d7049b40c765f1c2911797"},
	}
	files, err := cask.Migrations(migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < len(released) {
		t.Fatalf("%d migrations of the %d released", len(files), len(released))
	}
	for i, want := range released {
		if got := files[i]; got.Name != want.name || got.Checksum != want.checksum {
			t.Errorf("%s with the checksum %s was released as %s with %s: put the change in a new file", got.Name, got.Checksum, want.name, want.checksum)
		}
	}
}
