package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"llm-consolidated-memory/internal/domain"
)

func (s *Store) GetFileState(ctx context.Context, filePath string) (domain.FileState, bool, error) {
	var fs domain.FileState
	var source, status string
	var inode, device int64
	err := s.db.QueryRowContext(ctx, `
SELECT file_path, source, root_label, conversation_id, inode, device,
       file_size, mtime_ns, byte_offset, last_line_no, last_seq,
       status, last_error, updated_at
FROM ingested_files
WHERE file_path = ?`, filePath).Scan(
		&fs.FilePath, &source, &fs.RootLabel, &fs.ConversationID,
		&inode, &device, &fs.FileSize, &fs.MtimeNS,
		&fs.ByteOffset, &fs.LastLineNo, &fs.LastSeq,
		&status, &fs.LastError, &fs.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.FileState{}, false, nil
	}
	if err != nil {
		return domain.FileState{}, false, fmt.Errorf("get file state %s: %w", filePath, err)
	}
	fs.Source = domain.Source(source)
	fs.Status = domain.FileStatus(status)
	fs.Inode = uint64(inode)
	fs.Device = uint64(device)
	return fs, true, nil
}

func (s *Store) UpsertFileStateTx(ctx context.Context, tx *sql.Tx, fs domain.FileState) error {
	_, err := tx.ExecContext(ctx, `
INSERT INTO ingested_files (
    file_path, source, root_label, conversation_id, inode, device,
    file_size, mtime_ns, byte_offset, last_line_no, last_seq,
    status, last_error, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(file_path) DO UPDATE SET
    source = excluded.source,
    root_label = excluded.root_label,
    conversation_id = excluded.conversation_id,
    inode = excluded.inode,
    device = excluded.device,
    file_size = excluded.file_size,
    mtime_ns = excluded.mtime_ns,
    byte_offset = excluded.byte_offset,
    last_line_no = excluded.last_line_no,
    last_seq = excluded.last_seq,
    status = excluded.status,
    last_error = excluded.last_error,
    updated_at = excluded.updated_at`,
		fs.FilePath, string(fs.Source), fs.RootLabel, fs.ConversationID,
		int64(fs.Inode), int64(fs.Device), fs.FileSize, fs.MtimeNS,
		fs.ByteOffset, fs.LastLineNo, fs.LastSeq,
		string(fs.Status), fs.LastError, fs.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("upsert file state %s: %w", fs.FilePath, err)
	}
	return nil
}

func (s *Store) ListErroredFiles(ctx context.Context) ([]domain.FileState, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT file_path, source, root_label, conversation_id, inode, device,
       file_size, mtime_ns, byte_offset, last_line_no, last_seq,
       status, last_error, updated_at
FROM ingested_files
WHERE status != 'ok'
ORDER BY updated_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("list errored files: %w", err)
	}
	defer rows.Close()

	var out []domain.FileState
	for rows.Next() {
		var fs domain.FileState
		var source, status string
		var inode, device int64
		if err := rows.Scan(
			&fs.FilePath, &source, &fs.RootLabel, &fs.ConversationID,
			&inode, &device, &fs.FileSize, &fs.MtimeNS,
			&fs.ByteOffset, &fs.LastLineNo, &fs.LastSeq,
			&status, &fs.LastError, &fs.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan errored file: %w", err)
		}
		fs.Source = domain.Source(source)
		fs.Status = domain.FileStatus(status)
		fs.Inode = uint64(inode)
		fs.Device = uint64(device)
		out = append(out, fs)
	}
	return out, rows.Err()
}
