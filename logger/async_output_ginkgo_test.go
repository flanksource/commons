package logger

import (
	"bytes"
	"context"
	"errors"
	"io"
	"time"

	"github.com/onsi/ginkgo/v2"
	"github.com/onsi/gomega"
)

type outputWriterFunc func([]byte) (int, error)

func (write outputWriterFunc) Write(p []byte) (int, error) { return write(p) }

var _ = ginkgo.Describe("Asynchronous log output", func() {
	const firstLine = "first log\n"
	const secondLine = "second log\n"
	const thirdLine = "third log\n"

	ginkgo.It("bounds producers and shutdown while retaining ordered copies of admitted records", func() {
		var written bytes.Buffer
		started := make(chan struct{}, 2)
		release := make(chan struct{})
		ginkgo.DeferCleanup(func() {
			select {
			case <-release:
			default:
				close(release)
			}
		})
		sink := outputWriterFunc(func(p []byte) (int, error) {
			started <- struct{}{}
			<-release
			return written.Write(p)
		})
		limits := AsyncOutputOptions{MaxRecords: 2, MaxBytes: len(firstLine) + len(secondLine)}
		output, err := NewAsyncOutput(sink, limits)
		gomega.Expect(err).NotTo(gomega.HaveOccurred())
		gomega.Expect(output.Write([]byte(firstLine))).To(gomega.Equal(len(firstLine)))
		gomega.Eventually(started).Should(gomega.Receive())

		reused := []byte(secondLine)
		gomega.Expect(output.Write(reused)).To(gomega.Equal(len(secondLine)))
		clear(reused)
		gomega.Expect(output.Write([]byte(thirdLine))).To(gomega.Equal(len(thirdLine)))
		gomega.Expect(output.Stats()).To(gomega.Equal(AsyncOutputStats{
			PendingRecords: 2, PendingBytes: limits.MaxBytes, DroppedRecords: 1,
		}))

		cancelled, cancel := context.WithCancel(context.Background())
		cancel()
		gomega.Expect(output.Close(cancelled)).To(gomega.MatchError(context.Canceled))
		_, err = output.Write([]byte(thirdLine))
		gomega.Expect(err).To(gomega.MatchError(io.ErrClosedPipe))
		close(release)
		ctx, stop := context.WithTimeout(context.Background(), time.Second)
		defer stop()
		gomega.Expect(output.Close(ctx)).To(gomega.Succeed())
		gomega.Expect(written.String()).To(gomega.Equal(firstLine + secondLine))
		gomega.Expect(output.Stats()).To(gomega.Equal(AsyncOutputStats{DroppedRecords: 1}))
	})

	ginkgo.It("counts oversized records and sink errors and continues writing", func() {
		sinkError := errors.New("sink unavailable")
		var written bytes.Buffer
		sink := outputWriterFunc(func(p []byte) (int, error) {
			if string(p) == firstLine {
				return 0, sinkError
			}
			return written.Write(p)
		})
		var reported AsyncOutputStats
		const summary = "recovered with lost records\n"
		output, err := NewAsyncOutput(sink, AsyncOutputOptions{
			MaxRecords: 4, MaxBytes: len(summary),
			RecoveryRecord: func(stats AsyncOutputStats) []byte {
				reported = stats
				return []byte(summary)
			},
		})
		gomega.Expect(err).NotTo(gomega.HaveOccurred())
		oversized := bytes.Repeat([]byte(secondLine), 3)
		gomega.Expect(output.Write(oversized)).To(gomega.Equal(len(oversized)))
		gomega.Expect(output.Write([]byte(firstLine))).To(gomega.Equal(len(firstLine)))
		gomega.Expect(output.Write([]byte(secondLine))).To(gomega.Equal(len(secondLine)))
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		gomega.Expect(output.Close(ctx)).To(gomega.Succeed())
		gomega.Expect(written.String()).To(gomega.Equal(secondLine + summary))
		gomega.Expect(output.Stats()).To(gomega.Equal(AsyncOutputStats{
			DroppedRecords: 1, WriteErrors: 1, LastError: sinkError.Error(),
		}))
		gomega.Expect(reported).To(gomega.Equal(output.Stats()))
	})

	ginkgo.It("counts a blocked recovery record against the writer's capacity", func(ctx ginkgo.SpecContext) {
		started, release := make(chan struct{}), make(chan struct{})
		const summary = "recovered\n"
		sink := outputWriterFunc(func(p []byte) (int, error) {
			if string(p) == summary {
				close(started)
				<-release
			}
			return len(p), nil
		})
		limits := AsyncOutputOptions{
			MaxRecords: 1, MaxBytes: len(summary),
			RecoveryRecord: func(AsyncOutputStats) []byte { return []byte(summary) },
		}
		output, err := NewAsyncOutput(sink, limits)
		gomega.Expect(err).NotTo(gomega.HaveOccurred())
		ginkgo.DeferCleanup(func(ctx ginkgo.SpecContext) {
			close(release)
			gomega.Expect(output.Close(ctx)).To(gomega.Succeed())
		})
		oversized := bytes.Repeat([]byte(firstLine), 2)
		gomega.Expect(output.Write(oversized)).To(gomega.Equal(len(oversized)))
		gomega.Expect(output.Write([]byte(firstLine))).To(gomega.Equal(len(firstLine)))
		gomega.Eventually(ctx, started).Should(gomega.BeClosed())
		gomega.Expect(output.Write([]byte(firstLine))).To(gomega.Equal(len(firstLine)))
		gomega.Expect(output.Stats()).To(gomega.Equal(AsyncOutputStats{
			PendingRecords: 1, PendingBytes: len(summary), DroppedRecords: 2,
		}))
	})
})
