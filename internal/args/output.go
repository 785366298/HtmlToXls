package args

import (
	"fmt"
	"io"
)

func writeMessage(w io.Writer, message string) error {
	b := []byte(message + "\n")
	n, err := w.Write(b)
	if err != nil {
		return err
	}
	if n != len(b) {
		return io.ErrShortWrite
	}
	return nil
}

// Report sends the full message to the other stream if the intended one
// fails. The internal CLI historically prints errors on stdout too.
func Report(code int, message string, cli bool, stdout, stderr io.Writer) int {
	primary, fallback := stdout, stderr
	if code != 0 && !cli {
		primary, fallback = stderr, stdout
	}
	if err := writeMessage(primary, message); err != nil {
		if code == 0 {
			// Conversion already published a complete workbook. Keep it.
			message = fmt.Sprintf("工作簿已生成，但标准输出未能完整写入统计（%v）。\n%s", err, message)
			code = 1
		}
		if err := writeMessage(fallback, message); err != nil {
			// Neither stream works. The exit status is the only signal left.
			return code
		}
	}
	return code
}
