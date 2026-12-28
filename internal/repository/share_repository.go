package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/doug-martin/goqu/v9"
	_ "github.com/doug-martin/goqu/v9/dialect/mysql"

	"selfcloud/internal/db"
	"selfcloud/internal/domain"
)

const tableShares = "shares"

type shareRepo struct {
	db db.DBTX
}

func NewShareRepository(d db.DBTX) ShareRepository {
	return &shareRepo{db: d}
}

func shareSelectColumns() []any {
	return []any{"id", colToken, colUserID, colPath, "is_dir", "include_subdirs", "expires_at", "created_at"}
}

func scanShareRow(scanner interface{ Scan(dest ...any) error }) (*domain.Share, error) {
	s := &domain.Share{}
	if err := scanner.Scan(&s.ID, &s.Token, &s.UserID, &s.Path, &s.IsDir, &s.IncludeSubdirs, &s.ExpiresAt, &s.CreatedAt); err != nil {
		return nil, err
	}
	return s, nil
}

func (r *shareRepo) getShareWhere(ctx context.Context, where goqu.Ex, op string) (*domain.Share, error) {
	query, args, err := dialect.From(tableShares).
		Select(shareSelectColumns()...).
		Where(where).
		Limit(1).
		ToSQL()
	if err != nil {
		return nil, fmt.Errorf("failed to build SQL for %s: %w", op, err)
	}

	s, err := scanShareRow(r.db.QueryRowContext(ctx, query, args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to query share: %w", err)
	}
	return s, nil
}

func (r *shareRepo) Create(ctx context.Context, share *domain.Share) error {
	share.Path = normalizePath(share.Path)
	query, args, err := dialect.Insert(tableShares).
		Cols(colToken, colUserID, colPath, "is_dir", "include_subdirs", "expires_at", "created_at").
		Vals(goqu.Vals{share.Token, share.UserID, share.Path, share.IsDir, share.IncludeSubdirs, share.ExpiresAt, share.CreatedAt}).
		ToSQL()
	if err != nil {
		return fmt.Errorf("failed to build SQL for Create share: %w", err)
	}

	res, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("failed to insert share: %w", err)
	}

	if id, err := res.LastInsertId(); err == nil {
		share.ID = id
	}
	return nil
}

func (r *shareRepo) GetByToken(ctx context.Context, token string) (*domain.Share, error) {
	return r.getShareWhere(ctx, goqu.Ex{colToken: token}, "GetByToken")
}

func (r *shareRepo) GetByPath(ctx context.Context, userID int64, path string) (*domain.Share, error) {
	return r.getShareWhere(ctx, goqu.Ex{colUserID: userID, colPath: normalizePath(path)}, "GetByPath share")
}

func (r *shareRepo) ListByUserID(ctx context.Context, userID int64) ([]*domain.Share, error) {
	query, args, err := dialect.From(tableShares).
		Select(shareSelectColumns()...).
		Where(goqu.Ex{colUserID: userID}).
		Order(goqu.I("created_at").Desc()).
		ToSQL()
	if err != nil {
		return nil, fmt.Errorf("failed to build SQL for ListByUserID shares: %w", err)
	}

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query shares: %w", err)
	}
	defer rows.Close()

	var shares []*domain.Share
	for rows.Next() {
		s, err := scanShareRow(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to scan share: %w", err)
		}
		shares = append(shares, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed during shares iteration: %w", err)
	}

	return shares, nil
}

func (r *shareRepo) DeleteByToken(ctx context.Context, token string, userID int64) error {
	query, args, err := dialect.Delete(tableShares).
		Where(goqu.Ex{colToken: token, colUserID: userID}).
		ToSQL()
	if err != nil {
		return fmt.Errorf("failed to build SQL for DeleteByToken share: %w", err)
	}

	res, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("failed to delete share: %w", err)
	}

	if affected, _ := res.RowsAffected(); affected == 0 {
		return fmt.Errorf("share %q not found or access denied", token)
	}
	return nil
}

func (r *shareRepo) DeleteByPath(ctx context.Context, userID int64, path string) (int64, error) {
	query, args, err := dialect.Delete(tableShares).
		Where(goqu.Ex{colUserID: userID, colPath: normalizePath(path)}).
		ToSQL()
	if err != nil {
		return 0, fmt.Errorf("failed to build SQL for DeleteByPath share: %w", err)
	}

	res, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("failed to execute DeleteByPath share: %w", err)
	}

	affected, _ := res.RowsAffected()
	return affected, nil
}

func (r *shareRepo) DeleteByPrefix(ctx context.Context, userID int64, pathPrefix string) (int64, error) {
	pathPrefix = normalizePath(pathPrefix)
	if pathPrefix == "" {
		return 0, nil
	}

	var expr goqu.Expression
	if pathPrefix == "/" {
		expr = goqu.Ex{colUserID: userID}
	} else {
		escapedPrefix := escapeSQLLike(pathPrefix + "/")
		expr = goqu.And(
			goqu.Ex{colUserID: userID},
			goqu.Or(
				goqu.Ex{colPath: strings.TrimSuffix(pathPrefix, "/")},
				goqu.L("path LIKE ?", escapedPrefix+"%"),
			),
		)
	}

	query, args, err := dialect.Delete(tableShares).
		Where(expr).
		ToSQL()
	if err != nil {
		return 0, fmt.Errorf("failed to build SQL for DeleteByPrefix share: %w", err)
	}

	res, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("failed to execute DeleteByPrefix share: %w", err)
	}

	affected, _ := res.RowsAffected()
	return affected, nil
}
