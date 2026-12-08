package pi

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
)

// maxEntryBytes is the longest session line CountCompactions reads. A compaction entry holds
// its summary and the system checkpoint, so lines can be large.
const maxEntryBytes = 32 << 20

// CountCompactions is how many compaction entries a session file records. It counts every
// compaction in the file, on whichever branch it was made, which is what "compactions in
// this session" means to a person. The file is read line by line without being held in
// memory; an unreadable or missing file counts as none.
func CountCompactions(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), maxEntryBytes)
	n := 0
	for sc.Scan() {
		line := sc.Bytes()
		if !bytes.Contains(line, []byte(`"compaction"`)) { // the cheap test first: most lines are messages
			continue
		}
		var e struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(line, &e) == nil && e.Type == "compaction" {
			n++
		}
	}
	return n
}
