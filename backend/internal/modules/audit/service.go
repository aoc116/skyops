package audit

import (
	"context"
	"strings"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/models"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/repository"
)

type Service struct {
	repository *repository.AuditRepository
}

func NewService(repository *repository.AuditRepository) *Service {
	return &Service{repository: repository}
}

type Query struct {
	Page     int
	PageSize int
	Action   string
	Username string
}

type Result struct {
	Items      []models.AuditLog `json:"items"`
	Pagination Pagination        `json:"pagination"`
}

type Pagination struct {
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
	Total    int64 `json:"total"`
}

func (s *Service) List(
	ctx context.Context,
	query Query,
) (*Result, error) {
	if query.Page < 1 {
		query.Page = 1
	}

	if query.PageSize < 1 {
		query.PageSize = 20
	}

	if query.PageSize > 100 {
		query.PageSize = 100
	}

	query.Action = strings.TrimSpace(query.Action)
	query.Username = strings.TrimSpace(query.Username)

	items, total, err := s.repository.List(
		ctx,
		query.Page,
		query.PageSize,
		query.Action,
		query.Username,
	)

	if err != nil {
		return nil, err
	}

	if items == nil {
		items = []models.AuditLog{}
	}

	return &Result{
		Items: items,
		Pagination: Pagination{
			Page:     query.Page,
			PageSize: query.PageSize,
			Total:    total,
		},
	}, nil
}
