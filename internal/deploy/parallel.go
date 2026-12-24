package deploy

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/farjadtahir/uploy/internal/project"
	"github.com/farjadtahir/uploy/internal/transfer"
)

// connections is how many files may be sent at once.
func (s *Session) connections() int {
	switch {
	case s.Target.Parallel > 0:
		return s.Target.Parallel
	case s.Target.Method == "cpanel":
		return 1 // hosts limit how fast the API may be called
	}
	return 4
}

// stageAll uploads the files to the staging folder over several connections.
// Identical files are sent once. It returns how many an earlier, interrupted
// deploy had already sent, and the number of connections used.
func (s *Session) stageAll(ctx context.Context, first transfer.FS, p *Plan, upload []string, rep Reporter) (resumed, used int, err error) {
	var queue []string
	copies := map[string]int64{} // bytes of every file with this content
	for _, rel := range upload {
		e := p.manifest[rel]
		if _, seen := copies[e.Hash]; !seen {
			queue = append(queue, rel)
		}
		copies[e.Hash] += e.Size
	}

	var (
		mu     sync.Mutex
		wg     sync.WaitGroup
		done   int64
		next   int
		failed error
		// Logins still under way, to give up on once there is nothing left.
		dialing = map[int]context.CancelFunc{}
	)
	used = 1
	take := func() (string, project.Entry, bool) {
		mu.Lock()
		defer mu.Unlock()
		if failed != nil || next == len(queue) || ctx.Err() != nil {
			return "", project.Entry{}, false
		}
		rel := queue[next]
		next++
		if next == len(queue) {
			for _, giveUp := range dialing {
				giveUp()
			}
		}
		return rel, p.manifest[rel], true
	}
	work := func(fs transfer.FS) {
		for {
			rel, e, ok := take()
			if !ok {
				return
			}
			sent, err := s.stage(fs, e, func() (io.ReadCloser, error) {
				return os.Open(filepath.Join(p.dir, filepath.FromSlash(rel)))
			})
			mu.Lock()
			if err != nil {
				if failed == nil {
					failed = fmt.Errorf("%s: %w", rel, err)
				}
			} else {
				if !sent {
					resumed++
				}
				done += copies[e.Hash]
				rep.Progress(done, p.UploadBytes)
			}
			mu.Unlock()
		}
	}
	// Logging in can take seconds, so the extra connections join while the
	// first one is already sending.
	for i := 1; i < min(s.connections(), len(queue)); i++ {
		dctx, giveUp := context.WithCancel(ctx)
		defer giveUp()
		mu.Lock()
		dialing[i] = giveUp
		mu.Unlock()
		wg.Add(1)
		go func() {
			defer wg.Done()
			fs, err := s.connect(dctx)
			mu.Lock()
			delete(dialing, i)
			if err == nil {
				used++
			}
			mu.Unlock()
			if err != nil {
				return // many hosts limit logins; carry on with the ones there are
			}
			defer fs.Close()
			work(fs)
		}()
	}
	work(first)
	wg.Wait()
	if failed == nil {
		failed = ctx.Err()
	}
	return resumed, used, failed
}
