package query

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"

	"llm-consolidated-memory/internal/domain"
)

func ReadRawLines(path string, startLine, endLine int) ([]domain.RawLine, int, error) {
	if startLine < 1 {
		startLine = 1
	}
	if endLine < startLine {
		endLine = startLine
	}

	file, err := os.Open(path)
	if err != nil {
		return nil, 0, fmt.Errorf("open raw transcript %s: %w", path, err)
	}
	defer file.Close()

	reader := bufio.NewReaderSize(file, 128*1024)
	var offset int64
	lineNo := 0
	var out []domain.RawLine

	for {
		raw, readErr := reader.ReadBytes('\n')
		if readErr != nil && readErr != io.EOF {
			return nil, lineNo, fmt.Errorf("read raw transcript %s: %w", path, readErr)
		}
		if len(raw) == 0 && readErr == io.EOF {
			break
		}

		lineStart := offset
		offset += int64(len(raw))
		lineNo++

		if lineNo >= startLine && lineNo <= endLine {
			trimmed := bytes.TrimSuffix(raw, []byte("\n"))
			trimmed = bytes.TrimSuffix(trimmed, []byte("\r"))
			out = append(out, domain.RawLine{
				LineNumber: lineNo,
				ByteOffset: lineStart,
				Text:       string(trimmed),
			})
		}

		if readErr == io.EOF {
			break
		}
	}

	return out, lineNo, nil
}
