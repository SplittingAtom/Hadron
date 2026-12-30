package signin

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/splittingatom/hadron/internal/models"
)

// answerGoodFor is the oldest answer about a person that is used while another
// request is asking again. With the 30 seconds a change can take to show in
// Catalyst's answers, a person's keys follow them within 60.
const answerGoodFor = 30 * time.Second

// Standing says what somebody who is not at a browser is in Hadron now, and
// which Catalyst groups they are in: it is what their API keys go by. The role
// is empty for somebody who may not use Hadron. The error is ErrUnavailable
// when Catalyst has not answered about them for too long.
func (s *Service) Standing(ctx context.Context, userID uuid.UUID) (models.SiteRole, []string, error) {
	person, err := s.repo.Standing(ctx, userID)
	if err != nil {
		return "", nil, err
	}
	age := person.Age(time.Now())
	if age > checkEvery {
		mine, err := s.repo.BeginStandingCheck(ctx, userID, checkLease)
		if err != nil {
			return "", nil, err
		}
		if mine || age > answerGoodFor {
			asked, err := s.ask(ctx, userID)
			switch {
			case err == nil:
				person, age = asked, 0
			case errors.Is(err, ErrUnavailable), errors.Is(err, ErrNoDirectory):
				slog.Warn("could not check the owner of an API key with Catalyst", "error", err)
			default:
				return "", nil, err
			}
		}
	}
	if age > s.cfg.OfflineGrace {
		return "", nil, ErrUnavailable
	}
	if !person.Active {
		return "", nil, nil
	}
	return s.siteRole(person.GroupIDs, person.Recovered), person.GroupIDs, nil
}

// ask gets a person's standing from the directory and keeps it.
func (s *Service) ask(ctx context.Context, userID uuid.UUID) (*models.Standing, error) {
	// Not cut short when the client goes away: others may be waiting for it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), checkLease)
	defer cancel()
	entry, err := s.directory.Lookup(ctx, userID)
	if errors.Is(err, ErrUnknown) {
		entry, err = Entry{ID: userID, GroupIDs: []string{}}, nil
	}
	if err != nil {
		return nil, err
	}
	if err := s.repo.SaveStanding(ctx, userID, entry.Active, entry.GroupIDs); err != nil {
		return nil, err
	}
	return s.repo.Standing(ctx, userID)
}
