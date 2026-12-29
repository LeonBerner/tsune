package factory

import "strconv"

const maxShown = 100

// shown is a name that a stranger chose, short and with no character that changes the output around it.
func shown(name string) string {
	count, rest := 0, ""
	for at := range name {
		if count == maxShown {
			name, rest = name[:at], "..."
			break
		}
		count++
	}
	quoted := strconv.Quote(name)
	return quoted[1:len(quoted)-1] + rest
}

func ofRepository(file string) string { return ".tsune/" + shown(file) }
