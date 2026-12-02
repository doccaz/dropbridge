package server

import (
	"errors"
	"log"
	"path/filepath"
	"syscall"
)

// msgServerFull is all a customer is told: no sizes, no paths, nothing about the disk.
const msgServerFull = "the server is nearly full, try again later"

// isNoSpace reports whether err means the disk or the quota is out of room.
func isNoSpace(err error) bool {
	return err != nil && (errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT))
}

// enoughRoom is the disk guard: would an upload of size bytes still leave MinFree free? The bytes that
// unfinished uploads on the same file system are still going to write are counted too, because their staging
// files are sparse and the disk only fills as the chunks arrive. When the disk cannot be read (a stuck network
// mount) or the guard is off, the answer is yes: never block everyone because of a measuring problem.
// The caller holds diskMu.
func (p *public) enoughRoom(s *session, size int64) bool {
	if p.MinFree <= 0 {
		return true
	}
	dir := filepath.Join(s.root.Path, s.link.Subpath)
	_, free, ok := p.Space(dir)
	if !ok {
		log.Printf("disk guard: cannot read free space of %s, not enforcing", dir)
		return true
	}
	pending, err := p.Store.PendingBytes()
	if err != nil {
		log.Printf("disk guard: %v", err)
		return true
	}
	dev := p.Device(dir)
	var coming int64
	for d, n := range pending {
		if p.Device(d) == dev {
			coming += n
		}
	}
	return free-coming-size >= p.MinFree
}
