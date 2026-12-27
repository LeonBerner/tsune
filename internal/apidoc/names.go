package apidoc

import (
	"cmp"
	"slices"
	"strings"
)

const maxNear = 5

func ShortName(name string) string { return strings.ReplaceAll(name, packagePrefix, "") }

func (a API) names() []string {
	return slices.Concat(namesOf(a.Services), namesOf(a.Methods), namesOf(a.Messages), namesOf(a.Enums))
}

func (a API) Find(name string) []string {
	name = strings.ReplaceAll(strings.TrimPrefix(strings.TrimPrefix(name, "/"), "api/"), "/", ".")
	return slices.DeleteFunc(a.names(), func(full string) bool { return full != name && !strings.HasSuffix(full, "."+name) })
}

// Only gives one thing by its full name: a service with its methods, or a method with its request and its response.
func (a API) Only(name string) API {
	is := func(full string) bool { return full == name }
	only := API{
		Services: chosen(a.Services, is),
		Methods:  chosen(a.Methods, func(full string) bool { return is(full) || strings.HasPrefix(full, name+".") }),
		Messages: chosen(a.Messages, is),
		Enums:    chosen(a.Enums, is),
	}
	if methods := chosen(a.Methods, is); len(methods) == 1 {
		for _, part := range []string{methods[0].Request, methods[0].Response} {
			only.Messages = append(only.Messages, chosen(a.Messages, func(full string) bool { return full == part })...)
		}
	}
	return only
}

func (a API) Near(name string) []string {
	asked := plain(ShortName(name))
	if asked == "" {
		return nil
	}
	type candidate struct {
		name     string
		distance int
	}
	var near []candidate
	for _, full := range a.names() {
		short := ShortName(full)
		best := -1
		for _, form := range []string{plain(short), plain(short[strings.LastIndex(short, ".")+1:])} {
			distance, isNear := howNear(asked, form)
			if isNear && (best < 0 || distance < best) {
				best = distance
			}
		}
		if best >= 0 {
			near = append(near, candidate{short, best})
		}
	}
	slices.SortStableFunc(near, func(a, b candidate) int { return cmp.Compare(a.distance, b.distance) })
	var names []string
	for _, found := range near[:min(len(near), maxNear)] {
		names = append(names, found.name)
	}
	return names
}

func plain(name string) string {
	return strings.ToLower(strings.NewReplacer(".", "", "/", "", "_", "", "-", "").Replace(name))
}

func howNear(asked, name string) (distance int, near bool) {
	const shortestPart = 4
	longer, shorter := asked, name
	if len(longer) < len(shorter) {
		longer, shorter = shorter, longer
	}
	apart := len(longer) - len(shorter)
	if len(shorter) >= shortestPart && strings.Contains(longer, shorter) {
		return apart, true
	}
	most := max(len(asked)/5, 2)
	if apart > most {
		return 0, false
	}
	distance = changesBetween(asked, name)
	return distance, distance <= most
}

func changesBetween(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		before := row[0]
		row[0] = i + 1
		for j := range len(b) {
			changed := before
			if a[i] != b[j] {
				changed++
			}
			before = row[j+1]
			row[j+1] = min(changed, row[j]+1, row[j+1]+1)
		}
	}
	return row[len(b)]
}

type named interface{ fullName() string }

func namesOf[N named](list []N) []string {
	var names []string
	for _, item := range list {
		names = append(names, item.fullName())
	}
	return names
}

func chosen[N named](list []N, choose func(full string) bool) []N {
	found := []N{}
	for _, item := range list {
		if choose(item.fullName()) {
			found = append(found, item)
		}
	}
	return found
}
