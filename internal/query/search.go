package query

import (
	"context"

	"llm-consolidated-memory/internal/domain"
)

type SearchStore interface {
	Search(ctx context.Context, q domain.SearchQuery) (domain.SearchResult, error)
	ListConversations(ctx context.Context, filter domain.ListFilter) ([]domain.Conversation, error)
}

type SearchService struct {
	store SearchStore
}

func NewSearchService(store SearchStore) *SearchService {
	return &SearchService{store: store}
}

func (s *SearchService) Search(ctx context.Context, q domain.SearchQuery) (domain.SearchResult, error) {
	var err error
	if q.After != "" {
		q.After, err = domain.ParseTimeFilter(q.After, false)
		if err != nil {
			return domain.SearchResult{}, err
		}
	}
	if q.Before != "" {
		q.Before, err = domain.ParseTimeFilter(q.Before, true)
		if err != nil {
			return domain.SearchResult{}, err
		}
	}
	return s.store.Search(ctx, q)
}

func (s *SearchService) List(ctx context.Context, filter domain.ListFilter) ([]domain.Conversation, error) {
	var err error
	if filter.After != "" {
		filter.After, err = domain.ParseTimeFilter(filter.After, false)
		if err != nil {
			return nil, err
		}
	}
	if filter.Before != "" {
		filter.Before, err = domain.ParseTimeFilter(filter.Before, true)
		if err != nil {
			return nil, err
		}
	}
	return s.store.ListConversations(ctx, filter)
}
