package pi

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// Age is a short age label for the picker.
func Age(t time.Time, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

// Choose asks the user to pick one summary. An empty answer or anything that
// is not a listed number cancels.
func Choose(in io.Reader, out io.Writer, sums []Summary) (Summary, error) {
	if len(sums) == 0 {
		return Summary{}, fmt.Errorf("no sessions in this folder")
	}
	fmt.Fprintln(out, "Sessions")
	for i, s := range sums {
		name := s.Name
		if name == "" {
			name = "(empty)"
		}
		fmt.Fprintf(out, "  %d  %s  %s\n", i+1, name, s.Cwd)
	}
	fmt.Fprint(out, "number (empty cancels): ")
	line, _ := bufio.NewReader(in).ReadString('\n')
	n, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || n < 1 || n > len(sums) {
		return Summary{}, fmt.Errorf("cancelled")
	}
	return sums[n-1], nil
}
