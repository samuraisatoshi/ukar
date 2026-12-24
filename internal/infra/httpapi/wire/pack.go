package wire

import (
	"encoding/json"
	"strconv"
	"strings"
)

// JSONLen is the escaped JSON length of s without the surrounding quotes.
func JSONLen(s string) int {
	b, _ := json.Marshal(s)
	return len(b) - 2
}

// cutToFit cuts one line by runes (with a marker) until its JSON form fits room.
func cutToFit(line string, room int) string {
	max := room - 24
	for {
		if max < 0 {
			max = 0
		}
		c, _ := CutRunes(line, max)
		if JSONLen(c) <= room || max == 0 {
			return c
		}
		max = max * 9 / 10
	}
}

// PackLines joins whole lines (numbered from firstNo) until maxLines or room
// chars of JSON; a single line larger than room is cut. Returns text and last line no.
func PackLines(lines []string, firstNo int, numbered bool, room, maxLines int) (string, int) {
	var sb strings.Builder
	used, last := 0, firstNo-1
	for i, line := range lines {
		if i >= maxLines {
			break
		}
		no := firstNo + i
		if numbered {
			line = strconv.Itoa(no) + ": " + line
		}
		piece := line
		if i > 0 {
			piece = "\n" + line
		}
		cost := JSONLen(piece)
		if used+cost > room {
			if i == 0 {
				sb.WriteString(cutToFit(line, room))
				last = no
			}
			break
		}
		sb.WriteString(piece)
		used += cost
		last = no
	}
	return sb.String(), last
}
