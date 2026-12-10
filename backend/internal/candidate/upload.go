package candidate

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/jackc/pgx/v5"

	"jobpilot/backend/internal/platform/aiclient"
	"jobpilot/backend/internal/platform/db"
)

type resumeParser interface {
	ParseResume(context.Context, string, []byte) (aiclient.ParseResponse, error)
}

type DocumentStorage interface {
	Put(string, io.Reader) error
	Delete(string) error
}

type importedResume struct {
	DocumentKey string          `json:"document_key"`
	Draft       json.RawMessage `json:"draft"`
}

func (service *Service) importResume(ctx context.Context, candidate string, contents []byte) (importedResume, error) {
	var result importedResume
	mediaType, extension := documentType(contents)
	if mediaType == "" {
		return result, aiclient.ErrInvalidDocument
	}
	var revision time.Time
	if err := service.repo.pool.QueryRow(ctx, "SELECT updated_at FROM candidates WHERE id=$1", candidate).Scan(&revision); err != nil {
		return result, err
	}
	parsed, err := service.parser.ParseResume(ctx, mediaType, contents)
	if err != nil {
		if errors.Is(err, aiclient.ErrInvalidDocument) {
			return result, err
		}
		return result, fmt.Errorf("%w: %v", ErrWorkerUnavailable, err)
	}
	var name [16]byte
	_, _ = rand.Read(name[:])
	key := "candidates/" + candidate + "/uploads/" + hex.EncodeToString(name[:]) + extension
	if err := service.storage.Put(key, bytes.NewReader(contents)); err != nil {
		return result, err
	}
	// Once COMMIT has been attempted, a disconnect can leave its outcome unknown.
	// Keep the uploaded document in that case so a committed draft keeps its evidence source.
	readyToCommit := false
	err = db.InTx(ctx, service.repo.pool, func(tx pgx.Tx) error {
		current, err := lockCandidate(ctx, tx, candidate)
		if err != nil {
			return err
		}
		if !current.Equal(revision) {
			return ErrConflict
		}
		if err := replaceDraft(ctx, tx, candidate, key, parsed); err != nil {
			return err
		}
		draft, err := readJSON(ctx, tx, profileQuery, candidate, false)
		readyToCommit = err == nil
		result = importedResume{DocumentKey: key, Draft: draft}
		return err
	})
	if err != nil && !readyToCommit {
		err = errors.Join(err, service.storage.Delete(key))
	}
	return result, err
}

func documentType(content []byte) (string, string) {
	if len(content) == 0 || len(content) > aiclient.MaxDocumentBytes {
		return "", ""
	}
	if bytes.HasPrefix(content, []byte("%PDF-")) {
		return aiclient.PDF, ".pdf"
	}
	if !bytes.HasPrefix(content, []byte("PK\x03\x04")) {
		return "", ""
	}
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil || len(archive.File) > 256 {
		return "", ""
	}
	var manifest, document bool
	var expanded uint64
	seen := make(map[string]bool, len(archive.File))
	for _, item := range archive.File {
		if seen[item.Name] || item.UncompressedSize64 > 20<<20 || expanded+item.UncompressedSize64 > 20<<20 {
			return "", ""
		}
		seen[item.Name] = true
		expanded += item.UncompressedSize64
		manifest = manifest || item.Name == "[Content_Types].xml"
		document = document || item.Name == "word/document.xml"
	}
	if manifest && document {
		return aiclient.DOCX, ".docx"
	}
	return "", ""
}

func replaceDraft(ctx context.Context, tx pgx.Tx, candidateID, sourceKey string, parsed aiclient.ParseResponse) error {
	data, err := encodeDraft(&candidateDraft{parsed.Candidate})
	if err != nil {
		return err
	}
	if _, err := profiles.update(ctx, tx, "", candidateID, data); err != nil {
		return err
	}
	for _, model := range []draftResource{education, skills, experiences, projects, achievements} {
		if _, err := tx.Exec(ctx, "DELETE FROM "+model.table+" WHERE candidate_id=$1", candidateID); err != nil {
			return err
		}
	}
	add := func(model draftResource, parent string, value draftValue) (json.RawMessage, error) {
		data, err := encodeDraft(value)
		if err != nil {
			return nil, err
		}
		return model.create(ctx, tx, parent, data)
	}
	for i, record := range parsed.Education {
		if _, err := add(education, candidateID, &educationDraft{record, i}); err != nil {
			return err
		}
	}
	names := make(map[string]bool, len(parsed.Skills))
	for _, record := range parsed.Skills {
		value := &skillDraft{Skill: record}
		if err := value.normalize(); err != nil {
			return fmt.Errorf("%w: %s", ErrInvalidDraft, err)
		}
		if names[value.CanonicalName] {
			continue
		}
		names[value.CanonicalName] = true
		if _, err := add(skills, candidateID, value); err != nil {
			return err
		}
	}
	for i, record := range parsed.Experiences {
		if _, err := add(experiences, candidateID, &experienceDraft{record, i}); err != nil {
			return err
		}
	}
	for i, record := range parsed.Projects {
		added, err := add(projects, candidateID, &projectDraft{
			Title: record.Title, Tagline: record.Tagline, RepoURL: record.RepoURL, LiveURL: record.LiveURL,
			StartDate: record.StartDate, EndDate: record.EndDate, Technologies: record.Technologies,
			Summary: record.Summary, SortOrder: i,
		})
		if err != nil {
			return err
		}
		var project struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(added, &project); err != nil {
			return err
		}
		for _, claim := range record.Evidence {
			if _, err := add(evidence, project.ID, &evidenceDraft{Evidence: claim, SourceRef: sourceKey}); err != nil {
				return err
			}
		}
	}
	for i, record := range parsed.Achievements {
		if _, err := add(achievements, candidateID, &achievementDraft{record, i}); err != nil {
			return err
		}
	}
	return nil
}
