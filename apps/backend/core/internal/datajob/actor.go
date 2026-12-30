package datajob

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/dataio"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// Who queued a job, as they stand when it runs
// The upload route checks the uploader once, when the file arrives. The job runs later, detached from any request, and it
// used to run as nobody - which every guard that reads the context takes for core acting on its own, with nothing refused
// So an import outlived its uploader's access, and nothing a row touched could ask who was touching it
// Exports don't come through here: an export writes a file, and the download checks whoever asks for it each time
type Actors interface {
	// The job's actor as they are now, in a context the guards read. ErrActorInactive when the account is gone, disabled or
	// expired, and any other error when that couldn't be found out
	As(ctx context.Context, adminID, integrationID uuid.UUID) (context.Context, error)
	// The check the upload route made, asked again of that context. ErrNotPermitted when it no longer passes
	MayImport(ctx context.Context, res dataio.Resource, channelID uuid.UUID) error
}

var (
	ErrActorInactive = errors.New("the account that queued this import is no longer active")
	ErrNotPermitted  = errors.New("the account that queued this import may no longer run it")
	// A runner nobody gave the seam refuses rather than running every import as nobody again
	errNoActors = apperr.Unavailable("imports can't run here: nothing is set up to check who queued them")
)

func (s *Service) SetActors(a Actors) { s.actors = a }

// The context an import's rows run in, or why it may not run. Either refusal is the job's terminal failure, said in words
// the admin reading the job can act on
func (s *Service) asActor(ctx context.Context, job Job) (context.Context, error) {
	if s.actors == nil {
		return nil, errNoActors
	}
	res, err := s.reg.Get(job.Resource)
	if err != nil {
		return nil, err
	}
	actx, err := s.actors.As(ctx, job.AdminID, job.IntegrationID)
	if errors.Is(err, ErrActorInactive) {
		return nil, ErrActorInactive
	}
	if err != nil {
		return nil, fmt.Errorf("could not check who queued this import: %w", err)
	}
	if err := s.actors.MayImport(actx, res, job.ChannelID); err != nil {
		if !errors.Is(err, ErrNotPermitted) {
			return nil, fmt.Errorf("could not check who queued this import: %w", err)
		}
		if job.ChannelID != uuid.Nil && !res.GlobalFor(dataio.DirectionImport) {
			return nil, apperr.New("FORBIDDEN", apperr.ClassForbidden, fmt.Sprintf("the account that queued this import no longer holds %s on its channel", res.ImportPermission))
		}
		return nil, apperr.New("FORBIDDEN", apperr.ClassForbidden, fmt.Sprintf("the account that queued this import no longer holds %s", res.ImportPermission))
	}
	return actx, nil
}
