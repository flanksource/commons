package logger

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"sync"
)

type AsyncOutputOptions struct {
	MaxRecords int
	MaxBytes   int
	// RecoveryRecord formats the cumulative loss counters after the sink drains.
	// The worker writes the returned bytes directly to the destination.
	RecoveryRecord func(AsyncOutputStats) []byte
}

type AsyncOutputStats struct {
	PendingRecords int
	PendingBytes   int
	DroppedRecords uint64
	WriteErrors    uint64
	LastError      string
}

// AsyncOutput isolates callers from a slow log destination. Limits include
// the record being written. At capacity it drops incoming records and counts
// them in Stats. The caller retains ownership of the destination.
type AsyncOutput struct {
	mu     sync.Mutex
	sink   io.Writer
	queue  chan []byte
	done   chan struct{}
	limits AsyncOutputOptions
	closed bool
	stats  AsyncOutputStats
}

func NewAsyncOutput(sink io.Writer, options AsyncOutputOptions) (*AsyncOutput, error) {
	if sink == nil || options.MaxRecords <= 0 || options.MaxBytes <= 0 {
		return nil, fmt.Errorf("async log output requires a destination and positive limits for records and bytes")
	}
	out := &AsyncOutput{sink: sink, queue: make(chan []byte, options.MaxRecords), done: make(chan struct{}), limits: options}
	go out.drain()
	return out, nil
}

func (out *AsyncOutput) Write(p []byte) (int, error) {
	out.mu.Lock()
	defer out.mu.Unlock()
	if out.closed {
		return 0, io.ErrClosedPipe
	}
	if out.stats.PendingRecords == out.limits.MaxRecords || len(p) > out.limits.MaxBytes-out.stats.PendingBytes {
		out.stats.DroppedRecords++
		return len(p), nil
	}
	out.stats.PendingRecords++
	out.stats.PendingBytes += len(p)
	out.queue <- bytes.Clone(p)
	return len(p), nil
}

func (out *AsyncOutput) drain() {
	defer close(out.done)
	var reported AsyncOutputStats
	for record := range out.queue {
		err := out.writeRecord(record)
		out.mu.Lock()
		out.stats.PendingRecords--
		out.stats.PendingBytes -= len(record)
		stats := out.stats
		out.mu.Unlock()
		if out.limits.RecoveryRecord != nil && err == nil && stats.PendingRecords == 0 &&
			(stats.DroppedRecords != reported.DroppedRecords || stats.WriteErrors != reported.WriteErrors) {
			reported = stats
			if summary := out.limits.RecoveryRecord(stats); len(summary) != 0 {
				_ = out.writeRecord(summary)
			}
		}
	}
}

func (out *AsyncOutput) writeRecord(record []byte) error {
	n, err := out.sink.Write(record)
	if err == nil && n != len(record) {
		err = io.ErrShortWrite
	}
	if err != nil {
		out.mu.Lock()
		out.stats.WriteErrors++
		out.stats.LastError = err.Error()
		out.mu.Unlock()
	}
	return err
}

// Close stops admission and waits for the queue to drain until ctx expires.
// A blocked destination still owns its write. Calling Close again can wait
// for it after the destination recovers.
func (out *AsyncOutput) Close(ctx context.Context) error {
	out.mu.Lock()
	if !out.closed {
		out.closed = true
		close(out.queue)
	}
	out.mu.Unlock()
	select {
	case <-out.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (out *AsyncOutput) Stats() AsyncOutputStats {
	out.mu.Lock()
	defer out.mu.Unlock()
	return out.stats
}
