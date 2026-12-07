package ui

import (
	"bufio"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ---------- interactive input ----------

var stdin = bufio.NewReader(os.Stdin)

// stdinIsTerminal is true when a person is typing (as opposed to input coming from a pipe or file).
var stdinIsTerminal = func() bool {
	info, err := os.Stdin.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}()

// Prompt shows text followed by ": " (like PowerShell's Read-Host) and reads one line. ok is false
// if input ended before anything was typed (Ctrl-D, or a closed pipe), so callers can quit safely
// instead of treating "no input at all" as an empty answer.
func Prompt(text string) (line string, ok bool) {
	fmt.Print(text + ": ")
	line, err := stdin.ReadString('\n')
	if err != nil && line == "" {
		fmt.Println()
		return "", false
	}
	line = strings.TrimRight(line, "\r\n")
	if !stdinIsTerminal {
		// a terminal echoes what you type; piped input doesn't, so echo it to keep logs readable
		fmt.Println(line)
	}
	return line, true
}

var (
	rangeToken  = regexp.MustCompile(`^(\d+)[.\-]{1,2}(\d+)$`) // 1-3, 1..3, 1.3
	numberToken = regexp.MustCompile(`^\d+$`)
)

// A range wider than this is rejected as invalid instead of being expanded into millions of IDs.
const maxRangeSpan = 1_000_000

// At most this many out-of-range IDs are listed in the error message.
const maxListedIDs = 20

// ResolveSelection turns text like "1-3 5 ^2" into a sorted, de-duplicated list of IDs, where a
// leading ^ excludes an ID or range. Excluding with nothing included (e.g. just "^2") starts from
// every ID from 1 to limit. limit is the highest valid ID. On bad input it returns a plain-English
// reason instead (the whole input is rejected; nothing is acted on partially).
func ResolveSelection(input string, limit int) (ids []int, reason string) {
	include := map[int]bool{}
	exclude := map[int]bool{}

	for _, token := range strings.Fields(input) {
		invalid := fmt.Sprintf("'%s' is not a valid ID or range.", token)
		core := strings.TrimPrefix(token, "^")
		target := include
		if strings.HasPrefix(token, "^") {
			target = exclude
		}

		if m := rangeToken.FindStringSubmatch(core); m != nil {
			start, err1 := strconv.Atoi(m[1])
			finish, err2 := strconv.Atoi(m[2])
			if err1 != nil || err2 != nil {
				return nil, invalid
			}
			if start > finish {
				start, finish = finish, start
			}
			if finish-start > maxRangeSpan {
				return nil, invalid
			}
			for i := start; i <= finish; i++ {
				target[i] = true
			}
		} else if numberToken.MatchString(core) {
			n, err := strconv.Atoi(core)
			if err != nil {
				return nil, invalid
			}
			target[n] = true
		} else {
			return nil, invalid
		}
	}

	// An exclusion only makes sense against something: with no plain IDs given, "^2" means
	// "everything except 2", not "nothing at all".
	if len(include) == 0 && len(exclude) > 0 {
		for i := 1; i <= limit; i++ {
			include[i] = true
		}
	}

	// report every out-of-range ID together, so all the bad ones can be fixed at once
	var bad []int
	for _, set := range []map[int]bool{include, exclude} {
		for id := range set {
			if id < 1 || id > limit {
				bad = append(bad, id)
			}
		}
	}
	if len(bad) > 0 {
		sort.Ints(bad)
		var names []string
		for i, id := range bad {
			if i == 0 || id != bad[i-1] {
				names = append(names, strconv.Itoa(id))
			}
		}
		shown := strings.Join(names, ", ")
		if len(names) > maxListedIDs {
			shown = strings.Join(names[:maxListedIDs], ", ") + fmt.Sprintf(", ... (%d more)", len(names)-maxListedIDs)
		}
		return nil, fmt.Sprintf("ID(s) %s are out of range (1-%d).", shown, limit)
	}

	for id := range include {
		if !exclude[id] {
			ids = append(ids, id)
		}
	}
	sort.Ints(ids)
	return ids, ""
}
