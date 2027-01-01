package core

import (
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func requireOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func checkFile(t *testing.T, path, want string) {
	t.Helper()
	b, err := os.ReadFile(path)
	requireOK(t, err)
	if string(b) != want {
		t.Fatalf("%s unexpectedly changed (%d bytes)", filepath.Base(path), len(b))
	}
}

func noTemps(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	requireOK(t, err)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".htmltoxls-") {
			t.Fatalf("temporary file left in %s", dir)
		}
	}
}

func TestOutputDirectoryRetarget(t *testing.T) {
	// Step zero is the interval between a GUI prompt and the worker.
	for step := 0; step <= 4; step++ {
		t.Run(fmt.Sprintf("phase%d", step), func(t *testing.T) {
			dir := t.TempDir()
			source, dest, alias := filepath.Join(dir, "source"), filepath.Join(dir, "dest"), filepath.Join(dir, "chosen")
			requireOK(t, os.Mkdir(source, 0700))
			requireOK(t, os.Mkdir(dest, 0700))
			requireOK(t, os.Symlink(dest, alias))
			path, old, out := filepath.Join(source, "FAKE.xls"), filepath.Join(dest, "FAKE.xls"), filepath.Join(alias, "FAKE.xls")
			src := tableOf("FAKE-input")
			requireOK(t, os.WriteFile(path, []byte(src), 0600))
			requireOK(t, os.WriteFile(old, []byte("FAKE-old"), 0600))
			change := func() {
				requireOK(t, os.Remove(alias))
				requireOK(t, os.Symlink(source, alias))
			}
			var err error
			if step == 0 {
				target, e := PrepareOutput(out)
				requireOK(t, e)
				defer target.Close()
				if !target.Exists() {
					t.Fatal("absent at confirmation")
				}
				change()
				_, err = target.Convert(path, true, nil)
			} else {
				n := 0
				_, err = Convert(path, out, true, func(string) {
					n++
					if n == step {
						change()
					}
				})
			}
			if !errors.Is(err, errTargetChanged) {
				t.Fatal(err)
			}
			checkFile(t, path, src)
			checkFile(t, old, "FAKE-old")
			noTemps(t, source)
			noTemps(t, dest)
		})
	}
}

func TestOutputFileChanged(t *testing.T) {
	for _, mode := range []string{"replaced", "linked-input", "appeared", "appeared-force"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			src, dst := filepath.Join(dir, "input.html"), filepath.Join(dir, "out.xls")
			content := tableOf("FAKE-input")
			requireOK(t, os.WriteFile(src, []byte(content), 0600))
			replace := mode == "replaced" || mode == "linked-input"
			if replace {
				requireOK(t, os.WriteFile(dst, []byte("FAKE-old"), 0600))
			}
			want := "FAKE-new"
			n := 0
			_, err := Convert(src, dst, mode != "appeared", func(string) {
				n++
				if n != 3 {
					return
				}
				if replace {
					requireOK(t, os.Remove(dst))
				}
				if mode == "linked-input" {
					requireOK(t, os.Link(src, dst))
					want = content
				} else {
					requireOK(t, os.WriteFile(dst, []byte(want), 0600))
				}
			})
			if err == nil || n != 4 {
				t.Fatalf("phase %d: %v", n, err)
			}
			checkFile(t, src, content)
			checkFile(t, dst, want)
			noTemps(t, dir)
		})
	}
}

func TestMoveDuringWrite(t *testing.T) {
	for _, force := range []bool{false, true} {
		for _, failWrite := range []bool{false, true} {
			t.Run(fmt.Sprintf("force=%t/failWrite=%t", force, failWrite), func(t *testing.T) {
				parent := t.TempDir()
				dir, moved := filepath.Join(parent, "chosen"), filepath.Join(parent, "moved")
				requireOK(t, os.Mkdir(dir, 0700))
				path := filepath.Join(dir, "out.xls")
				if force {
					requireOK(t, os.WriteFile(path, []byte("FAKE-old"), 0600))
				}
				injected := errors.New("write interrupted")
				err := publish(path, force, func(w io.WriteSeeker) error {
					if _, err := w.Write([]byte("FAKE")); err != nil {
						return err
					}
					requireOK(t, os.Rename(dir, moved))
					// Recreate the old path with an unrelated file of the same
					// temporary name. Cleanup must never touch this directory.
					requireOK(t, os.Mkdir(dir, 0700))
					requireOK(t, os.WriteFile(w.(*tempWriter).file.Name(), []byte("FAKE-other"), 0600))
					if failWrite {
						return injected
					}
					return nil
				})
				want := errTargetChanged
				if failWrite {
					want = injected
				}
				if !errors.Is(err, want) {
					t.Fatal(err)
				}
				noTemps(t, moved)
				if force {
					checkFile(t, filepath.Join(moved, "out.xls"), "FAKE-old")
				} else if _, err := os.Stat(filepath.Join(moved, "out.xls")); !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
				files, err := os.ReadDir(dir)
				requireOK(t, err)
				if len(files) != 1 {
					t.Fatalf("replacement directory changed: %v", files)
				}
				checkFile(t, filepath.Join(dir, files[0].Name()), "FAKE-other")
			})
		}
	}
}

func TestReplacedTemporaryFile(t *testing.T) {
	for _, fail := range []bool{false, true} {
		dir := t.TempDir()
		dst := filepath.Join(dir, "out.xls")
		requireOK(t, os.WriteFile(dst, []byte("FAKE-old"), 0600))
		writeErr := errors.New("injected failure")
		var name string
		err := publish(dst, true, func(w io.WriteSeeker) error {
			name = w.(*tempWriter).file.Name()
			requireOK(t, os.Rename(name, filepath.Join(dir, "moved")))
			requireOK(t, os.WriteFile(name, []byte("FAKE-other"), 0600))
			if fail {
				return writeErr
			}
			return nil
		})
		if !errors.Is(err, errTempChanged) || !strings.Contains(err.Error(), "清理失败") || fail && !errors.Is(err, writeErr) {
			t.Fatalf("missing cleanup or write error: %v", err)
		}
		checkFile(t, dst, "FAKE-old")
		checkFile(t, name, "FAKE-other")
	}
}

// An equal-length rewrite can also have exactly the old timestamp, for
// example when the filesystem records only whole seconds.
func TestInPlaceEdits(t *testing.T) {
	for _, tc := range []struct {
		name                string
		editInput, existing bool
		stage               int
	}{
		{"confirmation", false, true, 0},
		{"old-before-read", false, true, 1},
		{"old-after-read", false, true, 2},
		{"old-before-write", false, true, 3},
		{"input-new", true, false, 2},
		{"input-overwrite", true, true, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			input, output := filepath.Join(dir, "FAKE.html"), filepath.Join(dir, "FAKE.xls")
			html, old := tableOf("FAKE-AAA"), "FAKE-old"
			requireOK(t, os.WriteFile(input, []byte(html), 0600))
			if tc.existing {
				requireOK(t, os.WriteFile(output, []byte(old), 0600))
			}
			target, err := PrepareOutput(output)
			requireOK(t, err)
			defer target.Close()
			want := errTargetChanged
			change := func() {
				path, value := output, "FAKE-new"
				if tc.editInput {
					path, value = input, tableOf("FAKE-BBB")
					html = value
					want = errInputChanged
				} else {
					old = value
				}
				before, err := os.Stat(path)
				requireOK(t, err)
				requireOK(t, os.WriteFile(path, []byte(value), 0600))
				requireOK(t, os.Chtimes(path, before.ModTime(), before.ModTime()))
				after, err := os.Stat(path)
				requireOK(t, err)
				if !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
					t.Fatal("test did not preserve file identity, length and timestamp")
				}
			}
			stage := 0
			if tc.stage == 0 {
				change()
			}
			report, err := target.Convert(input, tc.existing, func(string) {
				stage++
				if stage == tc.stage {
					change()
				}
			})
			if !errors.Is(err, want) || report != (Report{}) {
				t.Fatalf("unexpected result: %+v, %v", report, err)
			}
			checkFile(t, input, html)
			if tc.existing {
				checkFile(t, output, old)
			} else if _, err := os.Stat(output); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected target: %v", err)
			}
			noTemps(t, dir)
		})
	}
}

// The verification phase runs synchronously after Sync and Close. Exercise
// the real converter with no timing dependency and preserve inode and mtime.
func TestTempContentBeforePublish(t *testing.T) {
	for _, overwrite := range []bool{false, true} {
		for _, mode := range []string{"control", "truncate", "append", "header", "sheet-offset", "body", "tail"} {
			t.Run(fmt.Sprintf("%s/overwrite=%t", mode, overwrite), func(t *testing.T) {
				dir := t.TempDir()
				src, dst := filepath.Join(dir, "source.html"), filepath.Join(dir, "result.xls")
				html := tableOf("FAKE-one") + tableOf(strings.Repeat("文", 32767))
				requireOK(t, os.WriteFile(src, []byte(html), 0600))
				var old []byte
				if overwrite {
					requireOK(t, os.WriteFile(src, []byte(tableOf("FAKE-previous")), 0600))
					_, err := Convert(src, dst, false, nil)
					requireOK(t, err)
					old, err = os.ReadFile(dst)
					requireOK(t, err)
					requireOK(t, os.WriteFile(src, []byte(html), 0600))
				}
				var data []byte
				report, err := Convert(src, dst, overwrite, func(phase string) {
					if phase != "正在核对文件内容…" {
						return
					}
					files, e := filepath.Glob(filepath.Join(dir, ".htmltoxls-*"))
					requireOK(t, e)
					if len(files) != 1 {
						t.Fatal(files)
					}
					path := files[0]
					before, e := os.Stat(path)
					requireOK(t, e)
					data, e = os.ReadFile(path)
					requireOK(t, e)
					if len(data) < 65536 || string(data[:8]) != "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1" {
						t.Fatal("unfinished workbook")
					}
					switch mode {
					case "control":
						return
					case "truncate":
						data = nil
					case "append":
						data = append(data, 0)
					case "header":
						copy(data, "FAKEFILE")
					case "sheet-offset":
						pos := 512
						for le.Uint16(data[pos:]) != 0x85 {
							pos += 4 + int(le.Uint16(data[pos+2:]))
						}
						data[pos+4] ^= 1
					case "body":
						data[65536] ^= 1
					case "tail":
						data[len(data)-1] ^= 1
					}
					requireOK(t, os.WriteFile(path, data, 0600))
					requireOK(t, os.Chtimes(path, before.ModTime(), before.ModTime()))
					after, e := os.Stat(path)
					requireOK(t, e)
					if !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) || after.Size() != int64(len(data)) {
						t.Fatal("fault injection failed")
					}
				})
				checkFile(t, src, html)
				noTemps(t, dir)
				if mode == "control" {
					requireOK(t, err)
					if report.Sheets != 2 || len(data) == 0 {
						t.Fatal(report)
					}
					checkFile(t, dst, string(data))
					return
				}
				if !errors.Is(err, errTempChanged) || report != (Report{}) {
					t.Fatalf("got %+v, %v", report, err)
				}
				if overwrite {
					checkFile(t, dst, string(old))
				} else if _, e := os.Stat(dst); !errors.Is(e, os.ErrNotExist) {
					t.Fatalf("unexpected publication: %v", e)
				}
			})
		}
	}
}

// A post-write reread alone would accept corruption before the first Sync.
func TestTempContentDuringWrite(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "out.xls")
	requireOK(t, os.WriteFile(dst, []byte("FAKE-old"), 0600))
	b := parsed(t, tableOf("FAKE"))
	err := publish(dst, true, func(w io.WriteSeeker) error {
		requireOK(t, b.Write(w))
		_, err := w.(*tempWriter).file.WriteAt([]byte("X"), 512)
		return err
	})
	if !errors.Is(err, errTempChanged) {
		t.Fatal(err)
	}
	checkFile(t, dst, "FAKE-old")
	noTemps(t, dir)
}

// Intercept the comparison at the end of the real temporary-file read.
// No scheduling or filesystem timestamp granularity assumptions are needed.
type editOnComparison struct {
	hash.Hash
	edit func()
}

func (h editOnComparison) Sum(prefix []byte) []byte {
	h.edit()
	return h.Hash.Sum(prefix)
}

func TestEditDuringTempVerification(t *testing.T) {
	for _, mode := range []string{"target", "input-overwrite", "input-new"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			src, dst := filepath.Join(dir, "FAKE.html"), filepath.Join(dir, "FAKE.xls")
			html, old := tableOf("FAKE-A"), "FAKE-old"
			requireOK(t, os.WriteFile(src, []byte(html), 0600))
			existing := mode != "input-new"
			if existing {
				requireOK(t, os.WriteFile(dst, []byte(old), 0600))
			}
			target, err := PrepareOutput(dst)
			requireOK(t, err)
			defer target.Close()
			f, err := os.Open(src)
			requireOK(t, err)
			defer f.Close()
			info, err := f.Stat()
			requireOK(t, err)
			input := fileSnapshot{file: f, info: info}
			var data strings.Builder
			input.sum, err = input.digest(&data)
			requireOK(t, err)
			book := parsed(t, data.String())
			path, want := src, errInputChanged
			if mode == "target" {
				path, want = dst, errTargetChanged
			}
			edited := false
			err = target.publish(existing, func(w io.WriteSeeker) error {
				tw := w.(*tempWriter)
				tw.digest = editOnComparison{tw.digest, func() {
					before, e := os.Stat(path)
					requireOK(t, e)
					value := tableOf("FAKE-B")
					if path == src {
						html = value
					} else {
						value = "FAKE-new"
						old = value
					}
					file, e := os.OpenFile(path, os.O_WRONLY, 0)
					requireOK(t, e)
					_, e = file.WriteAt([]byte(value), 0)
					requireOK(t, e)
					requireOK(t, file.Close())
					requireOK(t, os.Chtimes(path, before.ModTime(), before.ModTime()))
					after, e := os.Stat(path)
					requireOK(t, e)
					if !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
						t.Fatal("injection changed identity, size or mtime")
					}
					edited = true
				}}
				return book.Write(w)
			}, &input, nil)
			if !edited || !errors.Is(err, want) {
				t.Fatalf("edited=%t, got %v, want %v", edited, err, want)
			}
			checkFile(t, src, html)
			if existing {
				checkFile(t, dst, old)
			} else if _, err := os.Stat(dst); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected output: %v", err)
			}
			noTemps(t, dir)
		})
	}
}
