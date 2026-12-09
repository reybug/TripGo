package createcommand

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/reybug/TripGo/internal/model"
)

type Usecase struct {
	create creator
	tx     txManager
	inbox  inbox
}

func New(c creator, t txManager, i inbox) *Usecase { return &Usecase{create: c, tx: t, inbox: i} }
func (u *Usecase) Execute(ctx context.Context, id uuid.UUID, data model.CreateTrip) (bool, error) {
	duplicate := false
	err := u.tx.Do(ctx, func(ctx context.Context) error {
		if err := u.inbox.Lock(ctx, id); err != nil {
			return err
		}
		found, err := u.inbox.Find(ctx, id)
		if err != nil {
			return err
		}
		if found {
			duplicate = true
			return nil
		}
		t, err := u.create.Execute(ctx, data)
		if err != nil {
			return err
		}
		return u.inbox.Save(ctx, id, t.ID)
	})
	if err != nil {
		return false, fmt.Errorf("create commanded trip: %w", err)
	}
	return duplicate, nil
}
