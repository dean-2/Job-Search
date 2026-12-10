package candidate

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type queryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

type resource struct {
	table   string
	parent  string
	columns string
	order   string
}

var profileFields = resource{"candidates", "", "full_name,email,phone,location,links,summary,target_roles", "created_at,id"}

func readJSON(ctx context.Context, q queryer, statement string, args ...any) (json.RawMessage, error) {
	var content json.RawMessage
	err := q.QueryRow(ctx, statement, args...).Scan(&content)
	return content, err
}

func (model resource) list(ctx context.Context, q queryer, parent string) (json.RawMessage, error) {
	sql := "SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY " + model.order + "), '[]'::jsonb) FROM " + model.table + " t"
	if model.parent == "" {
		return readJSON(ctx, q, sql)
	}
	return readJSON(ctx, q, sql+" WHERE "+model.parent+"=$1", parent)
}

func (model resource) get(ctx context.Context, q queryer, parent, id string) (json.RawMessage, error) {
	sql := "SELECT to_jsonb(t) FROM " + model.table + " t WHERE id=$1"
	if model.parent == "" {
		return readJSON(ctx, q, sql, id)
	}
	return readJSON(ctx, q, sql+" AND "+model.parent+"=$2", id, parent)
}

func (model resource) create(ctx context.Context, tx pgx.Tx, parent string, data []byte) (json.RawMessage, error) {
	columns := model.columns
	values := "v." + strings.ReplaceAll(columns, ",", ",v.")
	args := []any{data}
	if model.parent != "" {
		columns = model.parent + "," + columns
		values = "$2::uuid," + values
		args = append(args, parent)
	}
	sql := fmt.Sprintf("INSERT INTO %s AS t (%s) SELECT %s FROM jsonb_populate_record(NULL::%s,$1::jsonb) v RETURNING to_jsonb(t)",
		model.table, columns, values, model.table)
	return readJSON(ctx, tx, sql, args...)
}

func (model resource) update(ctx context.Context, tx pgx.Tx, parent, id string, data []byte) (json.RawMessage, error) {
	values := "v." + strings.ReplaceAll(model.columns, ",", ",v.")
	sql := fmt.Sprintf("UPDATE %s AS t SET (%s)=(SELECT %s FROM jsonb_populate_record(NULL::%s,$1::jsonb) v)", model.table, model.columns, values, model.table)
	args := []any{data, id}
	if model.parent == "" {
		sql += ", updated_at=clock_timestamp() WHERE id=$2"
	} else {
		sql += " WHERE id=$2 AND " + model.parent + "=$3"
		args = append(args, parent)
	}
	return readJSON(ctx, tx, sql+" RETURNING to_jsonb(t)", args...)
}

func (model resource) remove(ctx context.Context, tx pgx.Tx, parent, id string) error {
	sql := "DELETE FROM " + model.table + " WHERE id=$1"
	args := []any{id}
	if model.parent != "" {
		sql += " AND " + model.parent + "=$2"
		args = append(args, parent)
	}
	tag, err := tx.Exec(ctx, sql, args...)
	if err == nil && tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return err
}

const profileQuery = `
SELECT jsonb_build_object(
 'candidate', to_jsonb(c),
 'education', (SELECT coalesce(jsonb_agg(to_jsonb(e) ORDER BY e.sort_order,e.id), '[]') FROM education e WHERE e.candidate_id=c.id),
 'skills', (SELECT coalesce(jsonb_agg(to_jsonb(s) ORDER BY s.canonical_name,s.id), '[]') FROM skills s WHERE s.candidate_id=c.id),
 'experiences', (SELECT coalesce(jsonb_agg(to_jsonb(e) ORDER BY e.sort_order,e.id), '[]') FROM experiences e WHERE e.candidate_id=c.id),
 'projects', (
   SELECT coalesce(jsonb_agg(to_jsonb(p) || jsonb_build_object('evidence', (
     SELECT coalesce(jsonb_agg(to_jsonb(e) ORDER BY e.id), '[]')
     FROM project_evidence e WHERE e.project_id=p.id AND (NOT $2::boolean OR e.verified)
   )) ORDER BY p.sort_order,p.id), '[]')
   FROM projects p WHERE p.candidate_id=c.id
 ),
 'achievements', (SELECT coalesce(jsonb_agg(to_jsonb(a) ORDER BY a.sort_order,a.id), '[]') FROM achievements a WHERE a.candidate_id=c.id)
)
FROM candidates c WHERE c.id=$1`

func serializedSnapshot(ctx context.Context, tx pgx.Tx, candidate string) (json.RawMessage, error) {
	// Omit the mutable active version pointer and row timestamps from the immutable profile data.
	return readJSON(ctx, tx, "SELECT jsonb_set(profile,'{candidate}',(profile->'candidate') - ARRAY['active_profile_version_id','created_at','updated_at']) FROM ("+
		"SELECT ("+profileQuery+") AS profile) p", candidate, true)
}

func (repo *Repository) history(ctx context.Context, candidate, version string) (json.RawMessage, error) {
	if version != "" {
		return readJSON(ctx, repo.pool, `SELECT to_jsonb(v) FROM candidate_profile_versions v WHERE candidate_id=$1 AND id=$2`, candidate, version)
	}
	return readJSON(ctx, repo.pool, `SELECT
  (SELECT coalesce(jsonb_agg(to_jsonb(v)-'snapshot' ORDER BY version_number DESC),'[]')
   FROM candidate_profile_versions v WHERE v.candidate_id=c.id)
  FROM candidates c WHERE c.id=$1`, candidate)
}

func insertVersion(ctx context.Context, tx pgx.Tx, candidate string, snapshot json.RawMessage) (json.RawMessage, error) {
	return readJSON(ctx, tx, `WITH new_version AS (
   INSERT INTO candidate_profile_versions (candidate_id,version_number,snapshot)
   SELECT $1,coalesce(max(version_number),0)+1,$2::jsonb FROM candidate_profile_versions WHERE candidate_id=$1
   RETURNING *
 ), changed AS (
   UPDATE candidates c SET active_profile_version_id=v.id,updated_at=clock_timestamp()
   FROM new_version v WHERE c.id=v.candidate_id RETURNING c.id
 )
 SELECT to_jsonb(v) FROM new_version v JOIN changed c ON c.id=v.candidate_id`, candidate, snapshot)
}
