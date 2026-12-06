package ingest

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
)

const readerBufferSize = 256 * 1024

type LineHandler func(lineNo int, byteOffset int64, line []byte) error

func ScanCompleteLines(path string, startOffset int64, startLine int, handle LineHandler) (int64, int, error) {
	file, err := os.Open(path)
	if err != nil {
		return startOffset, startLine, fmt.Errorf("open transcript %s: %w", path, err)
	}
	defer file.Close()

	if startOffset > 0 {
		if _, err := file.Seek(startOffset, io.SeekStart); err != nil {
			return startOffset, startLine, fmt.Errorf("seek transcript %s to %d: %w", path, startOffset, err)
		}
	}

	reader := bufio.NewReaderSize(file, readerBufferSize)
	offset := startOffset
	lineNo := startLine

	for {
		raw, readErr := reader.ReadBytes('\n')
		if readErr != nil && readErr != io.EOF {
			return offset, lineNo, fmt.Errorf("read transcript %s at offset %d: %w", path, offset, readErr)
		}

		if readErr == io.EOF {
			if len(raw) == 0 || raw[len(raw)-1] != '\n' {
				return offset, lineNo, nil
			}
		}

		lineStartOffset := offset
		offset += int64(len(raw))
		lineNo++

		trimmed := bytes.TrimSuffix(raw, []byte("\n"))
		trimmed = bytes.TrimSuffix(trimmed, []byte("\r"))
		if err := handle(lineNo, lineStartOffset, trimmed); err != nil {
			return lineStartOffset, lineNo - 1, err
		}

		if readErr == io.EOF {
			return offset, lineNo, nil
		}
	}
}
