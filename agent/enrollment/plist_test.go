package enrollment

import (
	"log/slog"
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
	require.NoError(t, os.WriteFile(path, []byte(rcOneTokenFile), 0o600))

	got, err := loadPersisted(path)
	require.NoError(t, err)
	assert.Equal(t, int64(1796051054602152000), got.EnrolledLocallyAt.UnixNano())
	assert.Equal(t, testUUID, got.HostID)
}

// rcOneTokenFile is a token file as v0.10.0-rc.1 wrote it: every date with a fraction of a second, which macOS's plist parser rejects.
const rcOneTokenFile = `<?xml version="1.0" encoding="UTF-8"?>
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

// spec:agent-enrollment/the-token-file-is-a-property-list-macos-can-read/a-token-file-from-v0-10-0-rc-1-is-rewritten-at-startup
//
// An upgraded Mac must not wait for a token refresh before macOS tools can read its token file again, and a file already in the current
// format is left as it is.
func TestEnsure_RewritesTokenFileInCurrentFormat(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		onDisk      func(t *testing.T, path string)
		wantRewrite bool
	}{
		{"rc.1 file is rewritten", func(t *testing.T, path string) {
			t.Helper()
			require.NoError(t, os.WriteFile(path, []byte(rcOneTokenFile), 0o600))
		}, true},
		{"current file is left alone", func(t *testing.T, path string) {
			t.Helper()
			p, err := parseMinimalPlist([]byte(rcOneTokenFile))
			require.NoError(t, err)
			require.NoError(t, writePersisted(path, p))
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "enrolled.plist")
			tc.onDisk(t, path)
			before, err := os.Stat(path)
			require.NoError(t, err)

			_, err = Ensure(t.Context(), Options{ServerURL: "https://edr.example", TokenFile: path, Logger: slog.Default()})
			require.NoError(t, err)

			after, err := os.Stat(path)
			require.NoError(t, err)
			assert.Equal(t, tc.wantRewrite, !os.SameFile(before, after), "a rewrite renames a fresh file into place")
			raw, err := os.ReadFile(path) //nolint:gosec // the test's own temp file.
			require.NoError(t, err)
			assert.NotRegexp(t, `<date>[^<]*\.[^<]*</date>`, string(raw), "no date with a fraction of a second is left")
			reloaded, err := loadPersisted(path)
			require.NoError(t, err)
			assert.Equal(t, int64(1796051054602152000), reloaded.EnrolledLocallyAt.UnixNano(), "the policy stamp survives the rewrite")
			if plutil, lookErr := exec.LookPath("plutil"); lookErr == nil {
				assert.Equal(t, testUUID, plutilExtract(t, plutil, "host_id", path))
			}
		})
	}
}

// A rewrite that cannot land, here because the token file's directory is read-only, must not stop the agent: the token it loaded
// still works, and the next refresh retries the write.
func TestEnsure_StartsWhenTheRewriteFails(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only directory")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "enrolled.plist")
	require.NoError(t, os.WriteFile(path, []byte(rcOneTokenFile), 0o600))
	require.NoError(t, os.Chmod(dir, 0o500))       //nolint:gosec // the test's own temp dir, made read-only on purpose.
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // restore so t.TempDir can remove it.

	tp, err := Ensure(t.Context(), Options{ServerURL: "https://edr.example", TokenFile: path, Logger: slog.Default()})
	require.NoError(t, err)
	assert.Equal(t, testUUID, tp.HostID())
	raw, err := os.ReadFile(path) //nolint:gosec // the test's own temp file.
	require.NoError(t, err)
	assert.Equal(t, rcOneTokenFile, string(raw), "the unwritable file is left as it was")
}

func TestParseMinimalPlist_RejectsATruncatedInteger(t *testing.T) {
	t.Parallel()
	_, err := parseMinimalPlist([]byte(`<plist version="1.0"><dict><key>enrolled_locally_at</key><integer>1796`))
	require.Error(t, err)
}

// plutilExtract reads one key from a property list with macOS's own parser.
func plutilExtract(t *testing.T, plutil, key, path string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), plutil, "-extract", key, "raw", "-o", "-", path) //nolint:gosec // plutil on the test's file.
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "plutil reads %s: %s", key, out)
	return strings.TrimSpace(string(out))
}
