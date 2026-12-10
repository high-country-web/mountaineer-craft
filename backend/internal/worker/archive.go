package worker

import (
	"archive/tar"
	"archive/zip"
	"compress/flate"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
)

type limitedReader struct {
	source    io.Reader
	remaining int64
}

func (r *limitedReader) Read(b []byte) (int, error) {
	if int64(len(b)) > r.remaining+1 {
		b = b[:r.remaining+1]
	}
	n, err := r.source.Read(b)
	r.remaining -= int64(n)
	if r.remaining < 0 {
		return n, fmt.Errorf("archive exceeds configured byte limit")
	}
	return n, err
}

type limitedWriter struct {
	destination io.Writer
	remaining   int64
}

func (w *limitedWriter) Write(b []byte) (int, error) {
	if int64(len(b)) > w.remaining {
		return 0, fmt.Errorf("ZIP exceeds configured byte limit")
	}
	n, err := w.destination.Write(b)
	w.remaining -= int64(n)
	return n, err
}

type contextReader struct {
	ctx    context.Context
	source io.Reader
}

func (r contextReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.source.Read(b)
}

// Stream the tar into a ZIP without extracting paths onto the filesystem.
func worldZIP(ctx context.Context, source io.Reader, destination string, folders []string, maxBytes int64) (err error) {
	compressed := &limitedReader{source: contextReader{ctx, source}, remaining: maxBytes}
	gz, err := gzip.NewReader(compressed)
	if err != nil {
		return err
	}
	defer gz.Close()
	expanded := &limitedReader{source: gz, remaining: maxBytes}
	tr := tar.NewReader(expanded)
	f, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer func() {
		closeErr := f.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			os.Remove(destination)
		}
	}()
	zw := zip.NewWriter(&limitedWriter{destination: f, remaining: maxBytes})
	zw.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) { return flate.NewWriter(w, flate.BestSpeed) })
	counts := map[string]int{}
	for _, folder := range folders {
		counts[folder] = 0
	}
	names := map[string]bool{}
	levelDat := false
	for {
		header, readErr := tr.Next()
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
		name := header.Name
		for strings.HasPrefix(name, "./") {
			name = strings.TrimPrefix(name, "./")
		}
		name = strings.TrimSuffix(name, "/")
		if name == "" || name == "." {
			continue
		}
		if strings.HasPrefix(name, "/") || strings.ContainsAny(name, "\\:") || strings.ContainsFunc(name, func(r rune) bool { return r < 32 }) {
			return fmt.Errorf("unsafe path in backup")
		}
		parts := strings.Split(name, "/")
		for _, part := range parts {
			if part == "" || part == "." || part == ".." {
				return fmt.Errorf("unsafe path in backup")
			}
		}
		if _, allowed := counts[parts[0]]; !allowed || len(parts) < 2 || (header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA) || parts[len(parts)-1] == "session.lock" {
			continue
		}
		if names[name] {
			return fmt.Errorf("duplicate path in backup")
		}
		if len(names) >= 1000000 {
			return fmt.Errorf("too many world files")
		}
		names[name] = true
		counts[parts[0]]++
		if name == folders[0]+"/level.dat" && header.Size > 0 {
			levelDat = true
		}
		zh := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: header.ModTime}
		zh.SetMode(0644)
		entry, err := zw.CreateHeader(zh)
		if err != nil {
			return err
		}
		if _, err = io.Copy(entry, contextReader{ctx, tr}); err != nil {
			return err
		}
	}
	// Consume the gzip footer and any remaining tar padding to verify checksums
	// and enforce the limits on the entire compressed and expanded streams.
	if _, err = io.Copy(io.Discard, contextReader{ctx, expanded}); err != nil {
		return err
	}
	if !levelDat {
		return fmt.Errorf("backup is missing primary level.dat")
	}
	for folder, count := range counts {
		if count == 0 {
			return fmt.Errorf("backup is missing configured world data: %s", folder)
		}
	}
	if err = zw.Close(); err != nil {
		return err
	}
	return f.Sync()
}
