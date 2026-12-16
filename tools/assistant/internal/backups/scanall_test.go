package backups

import "sort"

// scanAll lists the backups of every camera folder, newest first (a test helper: the program scans one
// camera at a time).
func scanAll(root string) []Backup {
	var out []Backup
	for _, c := range Cameras(root) {
		out = append(out, Scan(root, c)...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date.After(out[j].Date) })
	return out
}
