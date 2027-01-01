package args

import (
	"errors"
	"io"
	"strings"
	"testing"
)

type shortWriter struct {
	n   int
	err error
}

func (w shortWriter) Write(p []byte) (int, error) {
	if w.n > len(p) {
		w.n = len(p)
	}
	return w.n, w.err
}

func TestWriteMessageDetectsShortWrites(t *testing.T) {
	if err := writeMessage(shortWriter{n: 1}, "统计"); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("short write error = %v", err)
	}
	want := "统计\n"
	if err := writeMessage(fullWriter{want: want}, "统计"); err != nil {
		t.Fatal(err)
	}
}

type fullWriter struct{ want string }

func (w fullWriter) Write(p []byte) (int, error) {
	if string(p) != w.want {
		return 0, errors.New("unexpected message")
	}
	return len(p), nil
}

func TestReportFallback(t *testing.T) {
	const stats = "未嵌入 1\n损坏 1"
	for _, cli := range []bool{true, false} {
		for _, failure := range []shortWriter{{}, {n: 8}, {n: 1, err: io.ErrClosedPipe}} {
			var backup strings.Builder
			if code := Report(0, stats, cli, failure, &backup); code != 1 ||
				!strings.Contains(backup.String(), "工作簿已生成") || !strings.HasSuffix(backup.String(), stats+"\n") {
				t.Errorf("cli %v: %d, %q", cli, code, backup.String())
			}
			backup.Reset()
			var out, diag io.Writer = &backup, failure
			if cli {
				out, diag = diag, out
			}
			if code := Report(2, "参数用法", cli, out, diag); code != 2 || backup.String() != "参数用法\n" {
				t.Errorf("error output cli %v: %d, %q", cli, code, backup.String())
			}
			if Report(0, stats, cli, failure, failure) == 0 {
				t.Fatal("both streams failed, but reported success")
			}
		}
	}
}
