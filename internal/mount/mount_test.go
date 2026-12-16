package mount

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestMountName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		host string
		path string
		want string
	}{
		{name: "home directory", host: "web01", path: "", want: "web01"},
		{name: "tilde is home", host: "web01", path: "~", want: "web01"},
		{name: "root", host: "web01", path: "/", want: "web01-root"},
		{name: "nested path", host: "web01", path: "/var/log", want: "web01-var-log"},
		{name: "trailing slash matches no slash", host: "web01", path: "/var/log/", want: "web01-var-log"},
		{name: "relative path", host: "web01", path: "var/log", want: "web01-var-log"},
		{name: "user at host", host: "deploy@web01", path: "", want: "deploy-web01"},
		{name: "dots kept", host: "web01.example.com", path: "", want: "web01.example.com"},
		{name: "spaces collapsed", host: "web01", path: "/my data/logs", want: "web01-my-data-logs"},
		{name: "host of only punctuation does not empty the name", host: "...", path: "", want: "host"},
		{name: "host of only dashes does not empty the name", host: "---", path: "/x", want: "host-x"},
		{name: "path of dots leaves no trailing separator", host: "web01", path: "..", want: "web01"},
		{name: "single dot path leaves no trailing separator", host: "web01", path: ".", want: "web01"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := MountName(tc.host, tc.path); got != tc.want {
				t.Errorf("MountName(%q, %q) = %q, want %q", tc.host, tc.path, got, tc.want)
			}
		})
	}
}

// TestMountNameSeparatesPaths guards the property that made a dedicated tool
// worth writing: two directories on one host have to get distinct mount points.
func TestMountNameSeparatesPaths(t *testing.T) {
	t.Parallel()
	root := MountName("web01", "/")
	logs := MountName("web01", "/var/log")
	home := MountName("web01", "")

	if root == logs || root == home || logs == home {
		t.Errorf("mount names collide: root=%q logs=%q home=%q", root, logs, home)
	}
}

func TestParseTarget(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		arg      string
		wantHost string
		wantPath string
		wantErr  bool
	}{
		{name: "host only", arg: "web01", wantHost: "web01"},
		{name: "host and path", arg: "web01:/var/log", wantHost: "web01", wantPath: "/var/log"},
		{name: "trailing colon is home", arg: "web01:", wantHost: "web01"},
		{name: "user at host", arg: "deploy@web01:/srv", wantHost: "deploy@web01", wantPath: "/srv"},
		{name: "path containing a colon", arg: "web01:/srv/a:b", wantHost: "web01", wantPath: "/srv/a:b"},
		{name: "empty", arg: "", wantErr: true},
		{name: "colon only", arg: ":/var", wantErr: true},
		{name: "flag like host", arg: "-oProxyCommand=id", wantErr: true},
		{name: "flag like host with a path", arg: "-o:/srv", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			host, path, err := ParseTarget(tc.arg)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseTarget(%q) = nil error, want an error", tc.arg)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseTarget(%q) error = %v", tc.arg, err)
			}
			if host != tc.wantHost || path != tc.wantPath {
				t.Errorf("ParseTarget(%q) = (%q, %q), want (%q, %q)",
					tc.arg, host, path, tc.wantHost, tc.wantPath)
			}
		})
	}
}

func TestSpecSource(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		spec Spec
		want string
	}{
		{name: "home", spec: Spec{Host: "web01"}, want: "web01:"},
		{name: "path", spec: Spec{Host: "web01", Path: "/var/log"}, want: "web01:/var/log"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.spec.Source(); got != tc.want {
				t.Errorf("Source() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSpecArgs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		spec Spec
		want []string
	}{
		{
			name: "no options",
			spec: Spec{Host: "web01", Target: "/mnt/web01"},
			want: []string{"web01:", "/mnt/web01"},
		},
		{
			name: "options joined",
			spec: Spec{Host: "web01", Target: "/mnt/web01", Options: []string{"reconnect", "idmap=user"}},
			want: []string{"web01:", "/mnt/web01", "-o", "reconnect,idmap=user"},
		},
		{
			name: "read only appended last",
			spec: Spec{Host: "web01", Target: "/mnt/web01", Options: []string{"reconnect"}, ReadOnly: true},
			want: []string{"web01:", "/mnt/web01", "-o", "reconnect,ro"},
		},
		{
			name: "read only with no other options",
			spec: Spec{Host: "web01", Target: "/mnt/web01", ReadOnly: true},
			want: []string{"web01:", "/mnt/web01", "-o", "ro"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.spec.Args(); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Args() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSpecCommandLineQuotesSpaces(t *testing.T) {
	t.Parallel()
	spec := Spec{Host: "web01", Path: "/my data", Target: "/mnt/web01"}
	got := spec.CommandLine()
	want := "sshfs 'web01:/my data' /mnt/web01"
	if got != want {
		t.Errorf("CommandLine() = %q, want %q", got, want)
	}
}

func TestTargetFor(t *testing.T) {
	t.Parallel()
	got := TargetFor("/home/me/sshfs", "web01", "/var/log")
	want := filepath.Join("/home/me/sshfs", "web01-var-log")
	if got != want {
		t.Errorf("TargetFor() = %q, want %q", got, want)
	}
}

func TestParseMountinfo(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
		want  []Mount
	}{
		{
			name:  "sshfs mount",
			input: "36 25 0:35 / /home/me/sshfs/web01 rw,nosuid,nodev - fuse.sshfs web01: rw,user_id=1000\n",
			want:  []Mount{{Target: "/home/me/sshfs/web01", Source: "web01:"}},
		},
		{
			name: "other filesystems skipped",
			input: "24 30 0:22 / /proc rw - proc proc rw\n" +
				"36 25 0:35 / /mnt/a rw - fuse.sshfs web01:/srv rw\n" +
				"40 25 0:41 / /mnt/b rw - ext4 /dev/sda1 rw\n",
			want: []Mount{{Target: "/mnt/a", Source: "web01:/srv"}},
		},
		{
			name:  "optional fields before the separator",
			input: "36 25 0:35 / /mnt/a rw shared:2 master:3 - fuse.sshfs web01: rw\n",
			want:  []Mount{{Target: "/mnt/a", Source: "web01:"}},
		},
		{
			name:  "escaped space in the mount point",
			input: `36 25 0:35 / /mnt/my\040data rw - fuse.sshfs web01:/srv rw` + "\n",
			want:  []Mount{{Target: "/mnt/my data", Source: "web01:/srv"}},
		},
		{
			name:  "no separator",
			input: "garbage line without the marker\n",
			want:  nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := parseMountinfo(strings.NewReader(tc.input))
			if err != nil {
				t.Fatalf("parseMountinfo() error = %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("parseMountinfo() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestParseMountOutput(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
		want  []Mount
	}{
		{
			name:  "macfuse sshfs mount",
			input: "web01:/srv on /Users/me/sshfs/web01 (macfuse, nodev, nosuid, mounted by me)\n",
			want:  []Mount{{Target: "/Users/me/sshfs/web01", Source: "web01:/srv"}},
		},
		{
			name:  "local disk skipped",
			input: "/dev/disk1s1 on / (apfs, local, journaled)\n",
			want:  nil,
		},
		{
			name:  "fuse mount without a host source skipped",
			input: "/dev/fuse on /mnt/other (fuse, rw)\n",
			want:  nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := parseMountOutput(strings.NewReader(tc.input)); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("parseMountOutput() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestUnescapeOctal(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "no escapes", input: "/mnt/plain", want: "/mnt/plain"},
		{name: "space", input: `/mnt/my\040data`, want: "/mnt/my data"},
		{name: "tab", input: `/mnt/a\011b`, want: "/mnt/a\tb"},
		{name: "backslash", input: `/mnt/a\134b`, want: `/mnt/a\b`},
		{name: "trailing backslash left alone", input: `/mnt/a\`, want: `/mnt/a\`},
		{name: "invalid escape left alone", input: `/mnt/a\99z`, want: `/mnt/a\99z`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := unescapeOctal(tc.input); got != tc.want {
				t.Errorf("unescapeOctal(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestSplitSource(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		source   string
		wantHost string
		wantPath string
	}{
		{name: "home", source: "web01:", wantHost: "web01"},
		{name: "path", source: "web01:/srv", wantHost: "web01", wantPath: "/srv"},
		{name: "no colon", source: "web01", wantHost: "web01"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			host, path := splitSource(tc.source)
			if host != tc.wantHost || path != tc.wantPath {
				t.Errorf("splitSource(%q) = (%q, %q), want (%q, %q)",
					tc.source, host, path, tc.wantHost, tc.wantPath)
			}
		})
	}
}

func TestPrepareTarget(t *testing.T) {
	t.Parallel()

	t.Run("creates a missing directory and reports it", func(t *testing.T) {
		t.Parallel()
		target := filepath.Join(t.TempDir(), "web01")
		created, err := PrepareTarget(t.Context(), target)
		if err != nil {
			t.Fatalf("PrepareTarget() error = %v", err)
		}
		if !created {
			t.Error("PrepareTarget() created = false, want true")
		}
		if info, err := os.Stat(target); err != nil || !info.IsDir() {
			t.Fatalf("PrepareTarget() did not create a directory: %v", err)
		}
	})

	t.Run("accepts an existing empty directory without claiming it", func(t *testing.T) {
		t.Parallel()
		created, err := PrepareTarget(t.Context(), t.TempDir())
		if err != nil {
			t.Errorf("PrepareTarget() error = %v, want nil", err)
		}
		if created {
			t.Error("PrepareTarget() created = true for a directory it did not make, want false")
		}
	})

	t.Run("refuses a directory holding files", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "keep"), []byte("data"), 0o600); err != nil {
			t.Fatalf("writing test file: %v", err)
		}
		if _, err := PrepareTarget(t.Context(), dir); !errors.Is(err, ErrTargetNotEmpty) {
			t.Errorf("PrepareTarget() error = %v, want %v", err, ErrTargetNotEmpty)
		}
	})

	t.Run("refuses a path that is a file", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatalf("writing test file: %v", err)
		}
		if _, err := PrepareTarget(t.Context(), path); err == nil {
			t.Error("PrepareTarget() on a file = nil error, want an error")
		}
	})
}

func TestFindIn(t *testing.T) {
	t.Parallel()
	mounts := []Mount{
		{Name: "logs", Target: "/home/u/sshfs/logs", Source: "web01:/var/log"},
		{Name: "web01", Target: "/home/u/sshfs/web01", Source: "web01:"},
	}

	tests := []struct {
		name       string
		query      string
		wantTarget string
		wantErr    bool
	}{
		{name: "by name", query: "logs", wantTarget: "/home/u/sshfs/logs"},
		{name: "by mount point", query: "/home/u/sshfs/web01", wantTarget: "/home/u/sshfs/web01"},
		{name: "unknown name", query: "nope", wantErr: true},
		{name: "unknown mount point", query: "/elsewhere", wantErr: true},
		{name: "empty", query: "", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := FindIn(mounts, tc.query)
			if tc.wantErr {
				if !errors.Is(err, ErrNotMounted) {
					t.Fatalf("FindIn(%q) error = %v, want %v", tc.query, err, ErrNotMounted)
				}
				return
			}
			if err != nil {
				t.Fatalf("FindIn(%q) error = %v", tc.query, err)
			}
			if got.Target != tc.wantTarget {
				t.Errorf("FindIn(%q).Target = %q, want %q", tc.query, got.Target, tc.wantTarget)
			}
		})
	}
}

// TestFindInResolvesARelativeMountPoint covers the path form a user actually
// types: "smount umount ./sshfs/logs" from their home directory names the same
// mount as the absolute path recorded in the table.
func TestFindInResolvesARelativeMountPoint(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	mounts := []Mount{{Name: "logs", Target: filepath.Join(dir, "logs")}}

	got, err := FindIn(mounts, filepath.Join(dir, ".", "logs"))
	if err != nil {
		t.Fatalf("FindIn() error = %v", err)
	}
	if got.Name != "logs" {
		t.Errorf("FindIn().Name = %q, want logs", got.Name)
	}
}

// TestFindInReturnsTheStoredMount checks the result points into the slice
// passed in, so a caller can act on the state it already probed rather than a
// copy that may disagree with it.
func TestFindInReturnsTheStoredMount(t *testing.T) {
	t.Parallel()
	mounts := []Mount{{Name: "logs", Target: "/mnt/logs", State: StateStale}}

	got, err := FindIn(mounts, "logs")
	if err != nil {
		t.Fatalf("FindIn() error = %v", err)
	}
	if got != &mounts[0] {
		t.Error("FindIn() returned a copy, want a pointer into the table it was given")
	}
	if got.State != StateStale {
		t.Errorf("State = %v, want the probed state to survive the lookup", got.State)
	}
}

func TestOwnsTarget(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		target string
		base   string
		want   bool
	}{
		{name: "derived mount point", target: "/home/u/sshfs/web01", base: "/home/u/sshfs", want: true},
		{name: "trailing slash on base", target: "/home/u/sshfs/web01", base: "/home/u/sshfs/", want: true},
		{name: "named with --at elsewhere", target: "/home/u/work/logs", base: "/home/u/sshfs", want: false},
		{name: "nested below the base", target: "/home/u/sshfs/a/b", base: "/home/u/sshfs", want: false},
		{name: "base itself", target: "/home/u/sshfs", base: "/home/u/sshfs", want: false},
		{name: "sibling sharing a prefix", target: "/home/u/sshfsold/web01", base: "/home/u/sshfs", want: false},
		{name: "empty base owns nothing", target: "/home/u/sshfs/web01", base: "", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := ownsTarget(tc.target, tc.base); got != tc.want {
				t.Errorf("ownsTarget(%q, %q) = %v, want %v", tc.target, tc.base, got, tc.want)
			}
		})
	}
}

func TestCleanupTargetLeavesNonEmptyDirectory(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "keep"), []byte("data"), 0o600); err != nil {
		t.Fatalf("writing test file: %v", err)
	}

	cleanupTarget(dir)

	if _, err := os.Stat(dir); err != nil {
		t.Errorf("cleanupTarget() removed a non-empty directory: %v", err)
	}
}

func TestSpecValidate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		spec    Spec
		wantErr error
	}{
		{name: "ordinary spec", spec: Spec{Host: "web01", Target: "/home/u/sshfs/web01"}},
		{name: "empty host", spec: Spec{Target: "/home/u/sshfs/web01"}, wantErr: ErrEmptyHost},
		{
			name:    "host sshfs would read as an option",
			spec:    Spec{Host: "-oProxyCommand=id", Target: "/home/u/sshfs/x"},
			wantErr: ErrFlagLikeArgument,
		},
		{
			name:    "mount point sshfs would read as an option",
			spec:    Spec{Host: "web01", Target: "-odebug"},
			wantErr: ErrFlagLikeArgument,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.spec.Validate()
			if tc.wantErr == nil {
				if err != nil {
					t.Errorf("Validate() error = %v, want nil", err)
				}
				return
			}
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("Validate() error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

// TestRunRejectsFlagLikeHostBeforeExec guards the boundary that matters: a host
// reaching sshfs from a favourites file never passed through ParseTarget, so
// Run has to refuse it itself rather than trusting the caller.
func TestRunRejectsFlagLikeHostBeforeExec(t *testing.T) {
	t.Parallel()
	spec := Spec{Host: "-oProxyCommand=id", Target: filepath.Join(t.TempDir(), "x")}
	err := Run(t.Context(), spec, nil, io.Discard, io.Discard)
	if !errors.Is(err, ErrFlagLikeArgument) {
		t.Errorf("Run() error = %v, want %v", err, ErrFlagLikeArgument)
	}
}

func TestForceUnmountFlag(t *testing.T) {
	t.Parallel()
	// macOS has no lazy unmount; passing -l there is a usage error.
	want := "-l"
	if runtime.GOOS == "darwin" {
		want = "-f"
	}
	if got := forceUnmountFlag(); got != want {
		t.Errorf("forceUnmountFlag() on %s = %q, want %q", runtime.GOOS, got, want)
	}
}

func TestStateString(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		state State
		want  string
	}{
		{name: "ok", state: StateOK, want: "ok"},
		{name: "stale", state: StateStale, want: "stale"},
		{name: "blocked", state: StateBlocked, want: "blocked"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.state.String(); got != tc.want {
				t.Errorf("State(%d).String() = %q, want %q", tc.state, got, tc.want)
			}
		})
	}
}

func TestProbeAnswersForALiveDirectory(t *testing.T) {
	t.Parallel()
	if got := probe(t.TempDir()); got != StateOK {
		t.Errorf("probe() on a plain directory = %v, want %v", got, StateOK)
	}
}

// stubUnmountTool puts a fake fusermount3 on PATH, so the unmount path can be
// exercised without a real FUSE mount to detach.
//
// It returns the file the stub writes its arguments to, one per line, and fails
// when told to so that a test can tell a refused unmount from a successful one.
//
// PATH is prepended rather than replaced: the stub is a shell script and still
// needs the utilities it runs.
func stubUnmountTool(t *testing.T, fail bool) (argsFile string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("stub relies on a shell script")
	}

	dir := t.TempDir()
	argsFile = filepath.Join(dir, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + argsFile + "\n"
	if fail {
		script += "echo 'fusermount3: entry for /x not found in /etc/mtab' >&2\nexit 1\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "fusermount3"), []byte(script), 0o755); err != nil {
		t.Fatalf("writing stub: %v", err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return argsFile
}

// A mount point smount derived is its own to tidy away once it is detached.
func TestUnmountRemovesADerivedMountPoint(t *testing.T) {
	stubUnmountTool(t, false)

	base := t.TempDir()
	target := filepath.Join(base, "web01")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatalf("creating mount point: %v", err)
	}

	if err := Unmount(t.Context(), target, base, false); err != nil {
		t.Fatalf("Unmount() error = %v", err)
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Unmount() left the derived mount point behind, stat err = %v", err)
	}
}

// A mount point named with --at belongs to whoever made it, so detaching it
// must not delete it.
func TestUnmountKeepsAMountPointItDoesNotOwn(t *testing.T) {
	stubUnmountTool(t, false)

	target := t.TempDir()
	if err := Unmount(t.Context(), target, t.TempDir(), false); err != nil {
		t.Fatalf("Unmount() error = %v", err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Errorf("Unmount() removed a mount point it does not own: %v", err)
	}
}

// Nothing is still mounted when the tool refuses, so the directory has to stay:
// removing it here would delete the mount point out from under a live mount.
func TestUnmountKeepsTheDirectoryWhenTheToolFails(t *testing.T) {
	stubUnmountTool(t, true)

	base := t.TempDir()
	target := filepath.Join(base, "web01")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatalf("creating mount point: %v", err)
	}

	err := Unmount(t.Context(), target, base, false)
	if err == nil {
		t.Fatal("Unmount() error = nil, want the tool's refusal")
	}
	// The tool says why, and that reason is more use than the exit status.
	// The message is the check: it carries the unmount tool's own reason
	if !strings.Contains(err.Error(), "not found in /etc/mtab") {
		t.Errorf("Unmount() error = %v, want it to carry what the tool said", err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Errorf("Unmount() removed the mount point after a failed unmount: %v", err)
	}
}

// stubSSHFS puts a fake sshfs on PATH, so the mount path can be exercised
// without a remote host to mount from.
//
// PATH is prepended rather than replaced: the stub is a shell script and still
// needs the utilities it runs.
//
// logged stands in for what ssh writes to the log named by -E, with the
// carriage returns ssh ends each line with. The stub returns the file it
// writes its arguments to, one per line.
//
// TMPDIR is pointed at the test as well, so the log directory a successful
// mount leaves behind is cleaned up with it.
func stubSSHFS(t *testing.T, fail bool, logged ...string) (argsFile string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("stub relies on a shell script")
	}

	dir := t.TempDir()
	argsFile = filepath.Join(dir, "args")
	loggedFile := filepath.Join(dir, "logged")
	var lines strings.Builder
	for _, line := range logged {
		lines.WriteString(line + "\r\n")
	}
	if err := os.WriteFile(loggedFile, []byte(lines.String()), 0o600); err != nil {
		t.Fatalf("writing stub log lines: %v", err)
	}

	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + argsFile + "\n" +
		"for arg; do\n" +
		"\tcase $arg in 'ssh_command=ssh -E '*) cat " + loggedFile + " >> \"${arg#'ssh_command=ssh -E '}\" ;; esac\n" +
		"done\n"
	if fail {
		script += "echo 'read: Connection reset by peer' >&2\nexit 1\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "sshfs"), []byte(script), 0o755); err != nil {
		t.Fatalf("writing stub: %v", err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TMPDIR", t.TempDir())
	return argsFile
}

// sshLogPath returns the log Run told the stub's ssh to write to, or "" when
// it did not set one.
func sshLogPath(t *testing.T, argsFile string) string {
	t.Helper()
	data, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("reading stub arguments: %v", err)
	}
	for arg := range strings.SplitSeq(string(data), "\n") {
		if path, ok := strings.CutPrefix(arg, "ssh_command=ssh -E "); ok {
			return path
		}
	}
	return ""
}

// The YubiKey case: a security key that is absent logs the signing failure
// and then the server's refusal, and the error has to lead with the first.
func TestRunExplainsAFailureFromTheSSHLog(t *testing.T) {
	signing := `sign_and_send_pubkey: signing failed for ED25519-SK "/home/u/.ssh/id_ed25519_sk": device not found`
	argsFile := stubSSHFS(t, true, signing, "u@web01: Permission denied (publickey).")

	spec := Spec{Host: "web01", Target: filepath.Join(t.TempDir(), "web01")}
	err := Run(t.Context(), spec, strings.NewReader(""), io.Discard, io.Discard)
	if err == nil {
		t.Fatal("Run() error = nil, want the failure sshfs reported")
	}
	want := "mounting web01: the security key is not plugged in, insert it and try again\n    " + signing
	// The message is the check: smount's diagnosis of the failure is the text
	if err.Error() != want {
		t.Errorf("Run() error = %q, want %q", err, want)
	}

	// Nothing is left running to write to it, so the directory goes too.
	path := sshLogPath(t, argsFile)
	if path == "" {
		t.Fatal("Run() did not point ssh's log at a file")
	}
	if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Run() left the ssh log directory behind after a failure, stat err = %v", err)
	}
}

// A log nothing explains is still better than sshfs's own message, so the end
// of it is shown as it is.
func TestRunShowsAnUnexplainedSSHLog(t *testing.T) {
	stubSSHFS(t, true, "first", "second", "something new went wrong")

	spec := Spec{Host: "web01", Target: filepath.Join(t.TempDir(), "web01")}
	err := Run(t.Context(), spec, strings.NewReader(""), io.Discard, io.Discard)
	if err == nil {
		t.Fatal("Run() error = nil, want the failure sshfs reported")
	}
	want := "mounting web01: exit status 1, ssh logged:\n    first\n    second\n    something new went wrong"
	// The message is the check: smount's diagnosis of the failure is the text
	if err.Error() != want {
		t.Errorf("Run() error = %q, want %q", err, want)
	}
}

// A mounted ssh holds the log open and a reconnect writes to it again by name,
// so the file goes but the directory has to stay for the reconnect to work.
func TestRunRemovesTheSSHLogAfterAMount(t *testing.T) {
	argsFile := stubSSHFS(t, false, "Warning: Permanently added 'web01' (ED25519) to the list of known hosts.")

	spec := Spec{Host: "web01", Target: filepath.Join(t.TempDir(), "web01")}
	if err := Run(t.Context(), spec, strings.NewReader(""), io.Discard, io.Discard); err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	path := sshLogPath(t, argsFile)
	if path == "" {
		t.Fatal("Run() did not point ssh's log at a file")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Run() left the ssh log behind after a mount, stat err = %v", err)
	}
	if _, err := os.Stat(filepath.Dir(path)); err != nil {
		t.Errorf("Run() removed the directory a reconnect writes its log to: %v", err)
	}
}

// sshfs takes the last ssh_command it is given, so adding one would quietly
// replace the user's own.
func TestRunLeavesTheUsersSSHCommand(t *testing.T) {
	argsFile := stubSSHFS(t, false)

	spec := Spec{Host: "web01", Target: filepath.Join(t.TempDir(), "web01"), Options: []string{"reconnect,ssh_command=myssh"}}
	if err := Run(t.Context(), spec, strings.NewReader(""), io.Discard, io.Discard); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if path := sshLogPath(t, argsFile); path != "" {
		t.Errorf("Run() set ssh's log to %s over the user's ssh_command", path)
	}
}

func TestDiagnose(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		logged       []string
		wantReason   string
		wantEvidence string
	}{
		{
			name:         "the agent refuses a key",
			logged:       []string{`sign_and_send_pubkey: signing failed for ED25519-SK "/home/u/.ssh/id_ed25519_sk" from agent: agent refused operation`, "u@web01: Permission denied (publickey)."},
			wantReason:   "the ssh agent refused to use the key, check a security key is plugged in and touched in time",
			wantEvidence: `sign_and_send_pubkey: signing failed for ED25519-SK "/home/u/.ssh/id_ed25519_sk" from agent: agent refused operation`,
		},
		{
			name: "a private key others can read",
			logged: []string{
				"@         WARNING: UNPROTECTED PRIVATE KEY FILE!          @",
				"Permissions 0644 for '/home/u/.ssh/id_ed25519' are too open.",
				`Load key "/home/u/.ssh/id_ed25519": bad permissions`,
				"u@web01: Permission denied (publickey).",
			},
			wantReason:   "ssh ignored /home/u/.ssh/id_ed25519 because others can read it, run 'chmod 600 /home/u/.ssh/id_ed25519'",
			wantEvidence: "Permissions 0644 for '/home/u/.ssh/id_ed25519' are too open.",
		},
		{
			name:         "the server refuses every key",
			logged:       []string{"u@web01: Permission denied (publickey,password)."},
			wantReason:   "the server rejected the login (it accepts publickey,password), 'ssh -v' shows which keys were offered",
			wantEvidence: "u@web01: Permission denied (publickey,password).",
		},
		{
			name: "a changed host key names the known_hosts entry",
			logged: []string{
				"@    WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!     @",
				"Offending ED25519 key in /home/u/.ssh/known_hosts:12",
				"Host key verification failed.",
			},
			wantReason:   "the host key has changed since /home/u/.ssh/known_hosts:12 recorded it, find out why before replacing it",
			wantEvidence: "Offending ED25519 key in /home/u/.ssh/known_hosts:12",
		},
		{
			name:         "a host key that is not trusted yet",
			logged:       []string{"Host key verification failed."},
			wantReason:   "the host key is not trusted yet, connect with ssh once to check and accept it",
			wantEvidence: "Host key verification failed.",
		},
		{
			name:         "a name that does not resolve",
			logged:       []string{"ssh: Could not resolve hostname web01.example: Name or service not known"},
			wantReason:   "web01.example does not resolve, check the name, its HostName, DNS or the VPN",
			wantEvidence: "ssh: Could not resolve hostname web01.example: Name or service not known",
		},
		{
			name:         "a refused connection names the port",
			logged:       []string{"ssh: connect to host 10.0.0.5 port 2222: Connection refused"},
			wantReason:   "10.0.0.5 refused the connection on port 2222, check the port and that sshd is running",
			wantEvidence: "ssh: connect to host 10.0.0.5 port 2222: Connection refused",
		},
		{
			name:         "a host that does not answer",
			logged:       []string{"ssh: connect to host 10.0.0.5 port 22: No route to host"},
			wantReason:   "10.0.0.5 did not answer, check the network or the VPN",
			wantEvidence: "ssh: connect to host 10.0.0.5 port 22: No route to host",
		},
		{
			name:         "no algorithm in common",
			logged:       []string{"Unable to negotiate with 10.0.0.5 port 22: no matching host key type found. Their offer: ssh-rsa"},
			wantReason:   "ssh and the server could not agree, no matching host key type found",
			wantEvidence: "Unable to negotiate with 10.0.0.5 port 22: no matching host key type found. Their offer: ssh-rsa",
		},
		{
			name:         "a server without sftp",
			logged:       []string{"subsystem request failed on channel 0"},
			wantReason:   "the server does not offer sftp, which sshfs needs",
			wantEvidence: "subsystem request failed on channel 0",
		},
		{
			name:         "a connection cut before login",
			logged:       []string{"kex_exchange_identification: Connection closed by remote host", "Connection closed by 10.0.0.5 port 22"},
			wantReason:   "the server closed the connection before login, often rate limiting such as fail2ban, or a jump host that could not get through",
			wantEvidence: "kex_exchange_identification: Connection closed by remote host",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			reason, evidence, ok := diagnose(tc.logged)
			if !ok {
				t.Fatalf("diagnose() found nothing in %q", tc.logged)
			}
			if reason != tc.wantReason {
				t.Errorf("reason = %q, want %q", reason, tc.wantReason)
			}
			if evidence != tc.wantEvidence {
				t.Errorf("evidence = %q, want %q", evidence, tc.wantEvidence)
			}
		})
	}
}

// A log that matches nothing has to fall through to showing the log itself
// rather than guess.
func TestDiagnoseFindsNothingInAnUnknownLog(t *testing.T) {
	t.Parallel()
	if reason, _, ok := diagnose([]string{"Warning: Permanently added 'web01' (ED25519) to the list of known hosts."}); ok {
		t.Errorf("diagnose() = %q, want no explanation", reason)
	}
}

// A mount point this call made is worth removing when the mount fails, so a
// refused mount does not litter the mount base with empty directories.
func TestRunRemovesAMountPointItCreated(t *testing.T) {
	stubSSHFS(t, true)

	target := filepath.Join(t.TempDir(), "web01")
	spec := Spec{Host: "web01", Target: target}

	err := Run(t.Context(), spec, strings.NewReader(""), io.Discard, io.Discard)
	if err == nil {
		t.Fatal("Run() error = nil, want the failure sshfs reported")
	}
	// The message points at ssh, which is the only thing that can say why.
	// The message is the check: smount's diagnosis of the failure is the text
	if !strings.Contains(err.Error(), "try 'ssh web01'") {
		t.Errorf("Run() error = %v, want it to suggest ssh", err)
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Run() left behind the mount point it created, stat err = %v", err)
	}
}

// An empty directory that was already there belongs to whoever made it, so a
// failed mount must leave it where it found it.
func TestRunKeepsAMountPointItDidNotCreate(t *testing.T) {
	stubSSHFS(t, true)

	target := t.TempDir()
	spec := Spec{Host: "web01", Target: target}

	if err := Run(t.Context(), spec, strings.NewReader(""), io.Discard, io.Discard); err == nil {
		t.Fatal("Run() error = nil, want the failure sshfs reported")
	}
	if _, err := os.Stat(target); err != nil {
		t.Errorf("Run() removed a mount point it did not create: %v", err)
	}
}

// A mount that succeeds keeps its mount point, which is the directory the
// filesystem is now attached to.
func TestRunKeepsTheMountPointOnSuccess(t *testing.T) {
	stubSSHFS(t, false)

	target := filepath.Join(t.TempDir(), "web01")
	spec := Spec{Host: "web01", Path: "/var/log", Target: target}

	if err := Run(t.Context(), spec, strings.NewReader(""), io.Discard, io.Discard); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Errorf("Run() removed the mount point after a successful mount: %v", err)
	}
}

// toolsOnPath replaces PATH with a directory holding only the named
// executables, so which unmount tool is chosen can be driven by which ones
// exist.
//
// PATH is replaced rather than prepended here, unlike the stubs that stand in
// for a tool: the question these tests ask is which tools are absent, and a
// real one further along the real PATH would answer it instead.
func toolsOnPath(t *testing.T, names ...string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("stub relies on a shell script")
	}

	dir := t.TempDir()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatalf("writing stub %s: %v", name, err)
		}
	}
	t.Setenv("PATH", dir)
	return dir
}

func TestUnmountTool(t *testing.T) {
	tests := []struct {
		name      string
		available []string
		force     bool
		wantTool  string
		wantArgs  []string
	}{
		{
			name:      "fuse3 is preferred where both are installed",
			available: []string{"fusermount3", "fusermount", "umount"},
			wantTool:  "fusermount3", wantArgs: []string{"-u"},
		},
		{
			name:      "fuse2 is used where fuse3 is absent",
			available: []string{"fusermount", "umount"},
			wantTool:  "fusermount", wantArgs: []string{"-u"},
		},
		{
			name:      "umount is the last resort",
			available: []string{"umount"},
			wantTool:  "umount", wantArgs: nil,
		},
		{
			name:      "forcing a fuse unmount detaches it lazily",
			available: []string{"fusermount3"},
			force:     true,
			wantTool:  "fusermount3", wantArgs: []string{"-uz"},
		},
		{
			name:      "forcing a umount uses the flag this platform spells it with",
			available: []string{"umount"},
			force:     true,
			wantTool:  "umount", wantArgs: []string{forceUnmountFlag()},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := toolsOnPath(t, tc.available...)

			bin, args, err := UnmountTool(tc.force)
			if err != nil {
				t.Fatalf("UnmountTool(%v) error = %v", tc.force, err)
			}
			if want := filepath.Join(dir, tc.wantTool); bin != want {
				t.Errorf("UnmountTool(%v) tool = %q, want %q", tc.force, bin, want)
			}
			if !reflect.DeepEqual(args, tc.wantArgs) {
				t.Errorf("UnmountTool(%v) args = %v, want %v", tc.force, args, tc.wantArgs)
			}
		})
	}
}

func TestUnmountToolWithNoneInstalled(t *testing.T) {
	toolsOnPath(t)

	if _, _, err := UnmountTool(false); !errors.Is(err, ErrNoUnmountTool) {
		t.Errorf("UnmountTool() error = %v, want %v", err, ErrNoUnmountTool)
	}
}

// The flags UnmountTool chooses are only useful if they reach the tool, so this
// follows a forced unmount all the way to the arguments it was run with.
func TestUnmountPassesTheForceFlagToTheTool(t *testing.T) {
	argsFile := stubUnmountTool(t, false)

	base := t.TempDir()
	target := filepath.Join(base, "web01")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatalf("creating mount point: %v", err)
	}

	if err := Unmount(t.Context(), target, base, true); err != nil {
		t.Fatalf("Unmount() error = %v", err)
	}

	recorded, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("reading recorded arguments: %v", err)
	}
	want := []string{"-uz", target}
	if got := strings.Fields(string(recorded)); !reflect.DeepEqual(got, want) {
		t.Errorf("tool ran with %v, want %v", got, want)
	}
}

// Describe is what a message reads back, so the colon that Source keeps for
// sshfs has to be gone: "mounting web01:" runs a sentence into its own
// punctuation.
func TestDescribe(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		host string
		path string
		want string
	}{
		{name: "remote home directory", host: "web01", want: "web01"},
		{name: "a remote path", host: "web01", path: "/var/log", want: "web01:/var/log"},
		{name: "the remote root", host: "web01", path: "/", want: "web01:/"},
		{name: "a user in the host", host: "deploy@web01", path: "/srv", want: "deploy@web01:/srv"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Both types describe a source, and both have to agree: one names
			// what is about to be mounted, the other what already is.
			spec := Spec{Host: tc.host, Path: tc.path}
			if got := spec.Describe(); got != tc.want {
				t.Errorf("Spec.Describe() = %q, want %q", got, tc.want)
			}
			mnt := Mount{Host: tc.host, Path: tc.path}
			if got := mnt.Describe(); got != tc.want {
				t.Errorf("Mount.Describe() = %q, want %q", got, tc.want)
			}
		})
	}
}

// Source keeps the trailing colon that asks sshfs for the remote home
// directory, which is the difference Describe exists to hide.
func TestDescribeDiffersFromSource(t *testing.T) {
	t.Parallel()
	spec := Spec{Host: "web01"}

	if got := spec.Source(); got != "web01:" {
		t.Errorf("Source() = %q, want the colon sshfs needs", got)
	}
	if got := spec.Describe(); got != "web01" {
		t.Errorf("Describe() = %q, want the colon dropped", got)
	}
}

func TestMountUnderBase(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		mount Mount
		base  string
		want  bool
	}{
		{name: "derived", mount: Mount{Target: "/home/t/sshfs/web01"}, base: "/home/t/sshfs", want: true},
		{name: "named with --at", mount: Mount{Target: "/home/t/scratch/logs"}, base: "/home/t/sshfs", want: false},
		{name: "nested deeper than the base", mount: Mount{Target: "/home/t/sshfs/a/b"}, base: "/home/t/sshfs", want: false},
		{name: "a trailing separator on the base", mount: Mount{Target: "/home/t/sshfs/web01"}, base: "/home/t/sshfs/", want: true},
		{name: "no base at all", mount: Mount{Target: "/home/t/sshfs/web01"}, base: "", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.mount.UnderBase(tc.base); got != tc.want {
				t.Errorf("UnderBase(%q) = %v, want %v", tc.base, got, tc.want)
			}
		})
	}
}
