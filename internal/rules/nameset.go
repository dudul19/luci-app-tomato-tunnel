package rules

import (
	"slices"
	"sort"
)

type nameSet struct {
	blob []byte
	off  []uint32
}

func newNameSet(names []string) nameSet {
	if len(names) == 0 {
		return nameSet{}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	n := 0
	for _, s := range names {
		n += len(s)
	}
	ns := nameSet{blob: make([]byte, 0, n), off: make([]uint32, 0, len(names)+1)}
	for _, s := range names {
		ns.off = append(ns.off, uint32(len(ns.blob)))
		ns.blob = append(ns.blob, s...)
	}
	ns.off = append(ns.off, uint32(len(ns.blob)))
	return ns
}

func (ns nameSet) Len() int {
	if len(ns.off) == 0 {
		return 0
	}
	return len(ns.off) - 1
}

func (ns nameSet) at(i int) []byte { return ns.blob[ns.off[i]:ns.off[i+1]] }

func (ns nameSet) Has(s string) bool {
	n := ns.Len()
	i := sort.Search(n, func(i int) bool { return string(ns.at(i)) >= s })
	return i < n && string(ns.at(i)) == s
}
