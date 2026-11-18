package rls

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"

	"golang.org/x/sync/errgroup"
)

// lineScanner is what a releaseScanner reads its lines from. A bufio.Scanner
// is one.
type lineScanner interface {
	Scan() bool
	Text() string
	Err() error
}

// releaseParser is what a releaseScanner parses its lines with. A *Parser is
// one, and a test wraps one to make a line panic.
type releaseParser interface {
	ParseRelease([]byte) Release
}

// releaseScanner is a release scanner that parses lines with a pool of
// workers.
//
// Results arrive on the channel in the order the workers finish, which is the
// input order only with one worker (withWorkers(1)). Each scanResult carries
// an ID, the 1-based position of its line in the input, so a consumer can
// restore the input order by it. A line that panicked the parser is skipped,
// which leaves a gap in the IDs, and Err reports the first such panic.
// newReleaseScanner starts runtime.NumCPU() workers unless withWorkers says
// otherwise.
//
// A scanner runs one Scan at a time: a second Scan may start once the channel
// of the first is closed. Each Scan starts its IDs at 1 and Err reports the
// current scan only.
type releaseScanner struct {
	parser  releaseParser
	workers int

	// mu guards err and errs, which the goroutines of a scan write and Err
	// reads.
	mu   sync.Mutex
	err  error
	errs []error
}

// newReleaseScanner creates a new release scanner.
func newReleaseScanner(p releaseParser, opts ...releaseScannerOption) *releaseScanner {
	scn := &releaseScanner{
		parser:  p,
		workers: runtime.NumCPU(),
	}
	for _, o := range opts {
		o(scn)
	}
	return scn
}

// newScanner creates a new release scanner using the default parser.
func newScanner(opts ...releaseScannerOption) *releaseScanner {
	return newReleaseScanner(DefaultParser, opts...)
}

// Scan scans until the context is closed, or the scanner is exhausted, and
// then closes the returned channel.
//
// Results arrive in the order the workers finish, which is the input order
// only with one worker (withWorkers(1)). The ID of a result is the 1-based
// position of the line in the input of this call, so a consumer can restore
// the order by it. A line that panicked the parser is skipped, which leaves a
// gap in the IDs, and Err reports the first such panic.
func (s *releaseScanner) Scan(ctx context.Context, scanner lineScanner) <-chan *scanResult {
	s.mu.Lock()
	s.err, s.errs = nil, nil
	s.mu.Unlock()

	eg, ctx := errgroup.WithContext(ctx)
	in, out := make(chan *scanResult), make(chan *scanResult)
	eg.Go(func() error {
		defer close(in)
		// the IDs belong to this call, so every Scan numbers its lines from 1
		var next int64
		for scanner.Scan() {
			select {
			case <-ctx.Done():
				return ctx.Err()
			default:
				next++
				v := scanResult{
					Line: strings.TrimSuffix(scanner.Text(), "\n"),
					ID:   next,
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case in <- &v:
				}
			}
		}
		return scanner.Err()
	})
	for i := range max(s.workers, 1) {
		eg.Go(func(worker int) func() error {
			return func() error {
				return s.run(ctx, worker, in, out)
			}
		}(i))
	}
	go func() {
		defer close(out)
		err := eg.Wait()
		s.mu.Lock()
		s.err = err
		s.mu.Unlock()
	}()
	return out
}

// ScanReader scans a reader until the context is closed, or the reader is
// exhausted. See Scan for the order of the results.
func (s *releaseScanner) ScanReader(ctx context.Context, r io.Reader) <-chan *scanResult {
	return s.Scan(ctx, bufio.NewScanner(r))
}

// run parses from in, places on out.
func (s *releaseScanner) run(ctx context.Context, worker int, in, out chan *scanResult) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case scan := <-in:
			if scan == nil {
				return nil
			}
			// a release that panics the parser must not take the worker with
			// it: recovering here and continuing keeps the remaining input
			// flowing. recovering at the func level instead would retire the
			// worker, and once every worker has retired the producer blocks
			// forever and the out channel is never closed.
			if !s.parse(worker, scan) {
				continue
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case out <- scan:
			}
		}
	}
}

// parse parses scan, recovering from a panic in the parser. Reports false when
// the parse panicked, in which case the error has been recorded and the scan
// should be skipped.
func (s *releaseScanner) parse(worker int, scan *scanResult) (ok bool) {
	defer func() {
		if err := recover(); err != nil {
			// Err reports only the first panic, so the others are not kept
			s.mu.Lock()
			if len(s.errs) == 0 {
				s.errs = append(s.errs, &scanRecoverError{worker, scan.ID, scan.Line, debug.Stack(), err})
			}
			s.mu.Unlock()
			ok = false
		}
	}()
	// the one copy of the line that the tags of the release share
	if p, ok := s.parser.(*Parser); ok {
		tags, end := parseCopy(p, scan.Line)
		scan.Release = p.state().builder.Build(tags, end)
		return true
	}
	scan.Release = s.parser.ParseRelease([]byte(scan.Line))
	return true
}

// Err returns the first recovered parser panic of the current scan if there
// is one, otherwise the error of the scanner or the context, and nil when the
// context was cancelled. It is safe to call at any time, but it is complete
// only once the channel of the scan is closed.
func (s *releaseScanner) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.errs) != 0 {
		return s.errs[0]
	}
	if !errors.Is(s.err, context.Canceled) {
		return s.err
	}
	return nil
}

// scanResult represents scanned work.
type scanResult struct {
	Release Release
	Line    string
	// ID is the 1-based position of the line in the input of the Scan call.
	// Results arrive in the order the workers finish, so a consumer restores
	// the input order by ID. A line that panicked the parser is skipped, which
	// leaves a gap in the IDs.
	ID int64
}

// scanRecoverError is a scan recover error.
type scanRecoverError struct {
	Worker int
	ID     int64
	S      string
	Stack  []byte
	Err    any
}

// Error satisfies the error interface.
func (err *scanRecoverError) Error() string {
	return fmt.Sprintf("%d: %d %q: %v", err.Worker, err.ID, err.S, err.Err)
}

// releaseScannerOption is a release scanner option.
type releaseScannerOption func(*releaseScanner)

// withWorkers is a release scanner option to set the number of workers. A
// number below 1 gives one worker.
func withWorkers(workers int) releaseScannerOption {
	return func(scn *releaseScanner) {
		scn.workers = workers
	}
}
