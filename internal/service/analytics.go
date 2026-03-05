package service

import (
	"context"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
	"github.com/splittingatom/hadron/internal/repository"
)

type AnalyticsService struct {
	repo *repository.AnalyticsRepo
}

func NewAnalyticsService(repo *repository.AnalyticsRepo) *AnalyticsService {
	return &AnalyticsService{repo: repo}
}

func (s *AnalyticsService) GetSummary(ctx context.Context, projectID uuid.UUID, days int) (*models.AnalyticsSummary, error) {
	overview, err := s.repo.GetOverview(ctx, projectID)
	if err != nil {
		return nil, err
	}

	velocity, err := s.repo.GetVelocity(ctx, projectID, days)
	if err != nil {
		return nil, err
	}

	costByType, err := s.repo.GetCostByType(ctx, projectID)
	if err != nil {
		return nil, err
	}

	costByAgent, err := s.repo.GetCostByAgent(ctx, projectID)
	if err != nil {
		return nil, err
	}

	agents, err := s.repo.GetAgentStats(ctx, projectID)
	if err != nil {
		return nil, err
	}

	specProgress, err := s.repo.GetSpecProgress(ctx, projectID)
	if err != nil {
		return nil, err
	}

	totalDone, firstAttempt, rate, err := s.repo.GetAcceptanceRate(ctx, projectID)
	if err != nil {
		return nil, err
	}

	return &models.AnalyticsSummary{
		Overview:       *overview,
		Velocity:       velocity,
		CostByType:     costByType,
		CostByAgent:    costByAgent,
		Agents:         agents,
		SpecProgress:   specProgress,
		AcceptanceRate: rate,
		TotalDone:      totalDone,
		FirstAttempt:   firstAttempt,
	}, nil
}

func (s *AnalyticsService) ExportCSV(ctx context.Context, projectID uuid.UUID) ([][]string, error) {
	return s.repo.ExportTicketsCSV(ctx, projectID)
}
