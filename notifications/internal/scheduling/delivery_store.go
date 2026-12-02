package scheduling

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (store *Store) SaveDeliveries(ctx context.Context, deliveries ...Delivery) error {
	err := gorm.G[Delivery](store.db, clause.OnConflict{DoNothing: true}).CreateInBatches(ctx, &deliveries, 100)

	return err
}
