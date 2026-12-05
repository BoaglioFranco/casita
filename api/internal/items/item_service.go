package items

import (
	"context"
	"fmt"
	"log"

	"github.com/BoaglioFranco/casita/api/internal/activity"
	"github.com/BoaglioFranco/casita/api/internal/database"
	"github.com/BoaglioFranco/casita/api/internal/notifications"
)

func NewItemService(db *database.Database, notificationService *notifications.NotificationService) *ItemService {
	return &ItemService{
		db:                  db,
		itemStore:           NewItemStore(db),
		notificationService: notificationService,
	}
}

func (service *ItemService) withTx(ctx context.Context, fn func(itemStore *ItemStore, activityStore *activity.ActivityStore) error) error {
	return service.db.WithTx(ctx, func(tx database.Executor) error {
		return fn(NewItemStore(tx), activity.NewActivityStore(tx))
	})
}

func (service *ItemService) CreateItem(ctx context.Context, params CreateItemParams) error {
	var listName string
	err := service.withTx(ctx, func(itemStore *ItemStore, activityStore *activity.ActivityStore) error {
		var err error
		listName, err = itemStore.GetListName(ctx, params.User.HouseholdID, params.ListID)
		if err != nil {
			return err
		}
		itemID, err := itemStore.InsertItem(ctx, InsertItemParams{
			ListID:          params.ListID,
			HouseholdID:     params.User.HouseholdID,
			Name:            params.Name,
			Description:     params.Description,
			CreatedByUserID: params.User.ID,
		})
		if err != nil {
			return err
		}

		return activityStore.RecordActivity(ctx, activity.RecordActivityParams{
			EventType:        activity.ActivityItemCreate,
			ActorUserID:      &params.User.ID,
			ListID:           &params.ListID,
			HouseholdID:      params.User.HouseholdID,
			ItemID:           &itemID,
			ItemNameSnapshot: &params.Name,
		})
	})
	if err != nil {
		return err
	}

	err = service.notificationService.NotifyOtherUsers(ctx, params.User.HouseholdID, params.User.ID, notifications.Notification{
		Title: "Item created",
		Body:  fmt.Sprintf("%s added to %s by %s", params.Name, listName, params.User.Name),
	})
	if err != nil {
		log.Printf("notify household: %v", err)
	}

	return nil
}

func (service *ItemService) DeleteItem(ctx context.Context, params DeleteItemParams) error {
	var itemName, listName string
	err := service.withTx(ctx, func(itemStore *ItemStore, activityStore *activity.ActivityStore) error {
		var err error
		listName, err = itemStore.GetListName(ctx, params.User.HouseholdID, params.ListID)
		if err != nil {
			return err
		}
		item, err := itemStore.GetItem(ctx, params.User.HouseholdID, params.ListID, params.ItemID)
		if err != nil {
			return err
		}
		itemName = item.Name

		if err := itemStore.DeleteItem(ctx, params.User.HouseholdID, params.ListID, params.ItemID); err != nil {
			return err
		}

		return activityStore.RecordActivity(ctx, activity.RecordActivityParams{
			EventType:        activity.ActivityItemDelete,
			ActorUserID:      &params.User.ID,
			ListID:           &params.ListID,
			HouseholdID:      params.User.HouseholdID,
			ItemNameSnapshot: &item.Name,
		})
	})

	if err != nil {
		return err
	}
	err = service.notificationService.NotifyOtherUsers(ctx, params.User.HouseholdID, params.User.ID, notifications.Notification{
		Title: "Item deleted",
		Body:  fmt.Sprintf("%s removed from %s by %s", itemName, listName, params.User.Name),
	})
	if err != nil {
		log.Printf("notify household: %v", err)
	}
	return nil
}
