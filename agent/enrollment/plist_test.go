package enrollment

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// spec:agent-enrollment/the-token-file-is-a-property-list-macos-can-read/macos-reads-the-token-file
//
// v0.10.0-rc.1 wrote every date with nanoseconds, which macOS's plist parser rejects, so plutil could not read host_id from the file.
// Where plutil exists (macOS), it is the judge: the assertion rests on Apple's parser, not on this package's own reader.
func TestPersistedFile_ReadableByMacOS(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "enrolled.plist")
	enrolledLocally := time.Date(2026, 11, 30, 15, 4, 14, 602152123, time.UTC)
	require.NoError(t, writePersisted(path, &Persisted{
		HostID:            testUUID,
		HostToken:         "v1.tok.mac",
		ServerURL:         "https://edr.example",
		EnrolledAt:        time.Date(2026, 11, 30, 15, 4, 14, 652694000, time.UTC),
		ExpiresAt:         time.Date(2026, 11, 30, 16, 4, 14, 0, time.UTC),
		EnrolledLocallyAt: enrolledLocally,
	}))

	raw, err := os.ReadFile(path) //nolint:gosec // the test's own temp file.
	require.NoError(t, err)
	dates := regexp.MustCompile(`<date>([^<]*)</date>`).FindAllStringSubmatch(string(raw), -1)
	require.Len(t, dates, 2, "enrolled_at and expires_at")
	for _, d := range dates {
		assert.NotContains(t, d[1], ".", "a plist date with a fraction of a second is one macOS rejects")
	}

	got, err := loadPersisted(path)
	require.NoError(t, err)
	assert.True(t, enrolledLocally.Equal(got.EnrolledLocallyAt), "the enrollment time still round-trips to the nanosecond")

	plutil, err := exec.LookPath("plutil")
	if err != nil {
		t.Log("no plutil on this platform; the date-format assertions above stand in for it")
		return
	}
	assert.Equal(t, testUUID, plutilExtract(t, plutil, "host_id", path))
	assert.Equal(t, "1796051054602152123", plutilExtract(t, plutil, "enrolled_locally_at", path))
}

// spec:agent-enrollment/the-token-file-is-a-property-list-macos-can-read/an-enrollment-time-written-as-a-date-still-loads
//
// A Mac that ran v0.10.0-rc.1 holds the enrollment time as a date with nanoseconds. Losing it would forward policies unstamped until
// the next enrollment, so it must still load, to the nanosecond, after the upgrade.
func TestPersistedFile_LoadsEnrollmentTimeWrittenAsDate(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "enrolled.plist")
	rcFile := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>host_id</key><string>` + testUUID + `</string>
  <key>host_token</key><string>v1.tok.mac</string>
  <key>server_url</key><string>https://edr.example</string>
  <key>enrolled_at</key><date>2026-11-30T15:04:14.652694Z</date>
  <key>expires_at</key><date>2026-11-30T16:04:14Z</date>
  <key>enrolled_locally_at</key><date>2026-11-30T15:04:14.602152Z</date>
</dict></plist>
`
	require.NoError(t, os.WriteFile(path, []byte(rcFile), 0o600))

	got, err := loadPersisted(path)
	require.NoError(t, err)
	assert.Equal(t, int64(1796051054602152000), got.EnrolledLocallyAt.UnixNano())
	assert.Equal(t, testUUID, got.HostID)
}

// plutilExtract reads one key from a property list with macOS's own parser.
func plutilExtract(t *testing.T, plutil, key, path string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), plutil, "-extract", key, "raw", "-o", "-", path) //nolint:gosec // plutil on the test's file.
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "plutil reads %s: %s", key, out)
	return strings.TrimSpace(string(out))
}
