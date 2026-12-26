//go:build windows

package desktop

import (
	"crypto/rand"
	"encoding/hex"
	"testing"
)

// testRegistryRoot returns a random key below HKEY_CURRENT_USER that is deleted when the test ends.
func testRegistryRoot(t *testing.T) string {
	t.Helper()
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		t.Fatal(err)
	}
	root := `Software\gdrive-bisync-test-` + hex.EncodeToString(random)
	t.Cleanup(func() {
		for _, key := range []string{root + `\Run`, root + `\Uninstall`, root} {
			_ = deleteKey(key)
		}
	})
	return root
}

func TestStringValueRoundTrip(t *testing.T) {
	root := testRegistryRoot(t)
	if err := setStringValue(root, "Name", "gdrive-bisync"); err != nil {
		t.Fatal(err)
	}
	got, err := readStringValue(root, "Name")
	if err != nil || got != "gdrive-bisync" {
		t.Fatalf("readStringValue = %q, %v; want %q", got, err, "gdrive-bisync")
	}
	exists, err := valueExists(root, "Name")
	if err != nil || !exists {
		t.Fatalf("valueExists = %v, %v; want true", exists, err)
	}
	if err := deleteValue(root, "Name"); err != nil {
		t.Fatal(err)
	}
	if err := deleteValue(root, "Name"); err != nil {
		t.Fatalf("second deleteValue = %v; want nil", err)
	}
	exists, err = valueExists(root, "Name")
	if err != nil || exists {
		t.Fatalf("valueExists after delete = %v, %v; want false", exists, err)
	}
	_, err = readStringValue(root, "Name")
	if !isMissing(err) {
		t.Fatalf("readStringValue after delete = %v; want a missing-value error", err)
	}
}

func TestMissingKeysAreNotErrors(t *testing.T) {
	missing := testRegistryRoot(t) + `\missing`
	exists, err := valueExists(missing, "Name")
	if err != nil || exists {
		t.Fatalf("valueExists on missing key = %v, %v; want false, nil", exists, err)
	}
	if err := deleteValue(missing, "Name"); err != nil {
		t.Fatalf("deleteValue on missing key = %v; want nil", err)
	}
	if err := deleteKey(missing); err != nil {
		t.Fatalf("deleteKey on missing key = %v; want nil", err)
	}
}
