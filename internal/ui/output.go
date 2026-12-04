
// ---------- output helpers ----------

var useColor bool

// PowerShell's console colour names mapped to ANSI codes. As in PowerShell, plain names like
// "Red" are the bright variants and "Gray"/"DarkGray" are the two greys.
var ansi = map[string]string{
	"Gray": "38", "DarkGray": "39", "Red": "91", "Green": "92",
	"Yellow": "93", "Blue": "94", "Magenta": "95", "Cyan": "96",
}

func paint(color, s string) string {
	code, ok := ansi[color]
	if !useColor || !ok {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func say(color, s string)       { fmt.Println(paint(color, s)) }
func sayInline(color, s string) { fmt.Print(paint(color, s)) }

// pad right-pads s with spaces to the given width, counting characters rather than bytes.
func pad(s string, width int) string {
	if n := utf8.RuneCountInString(s); n < width {
		return s + strings.Repeat(" ", width-n)
	}
	return s
}

// fail prints the standard red error (plus any guidance lines) and stops with exit code 1.
func fail(msg string, guidance ...string) {
	fmt.Println()
	say("Red", msg)
	for _, line := range guidance {
		fmt.Println(line)
	}
	fmt.Println()
	os.Exit(1)
}
