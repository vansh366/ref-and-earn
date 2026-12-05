package main

import (
	"fmt"
	"sync"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// Channel is a force-subscribe channel that was added from the /admin panel.
type Channel struct {
	ID       int64  `bson:"_id"`
	Title    string `bson:"title"`
	Username string `bson:"username"`
}

var (
	channelColl *mongo.Collection
	envFSubIds  []int64 // channels given in FSUB_IDS (.env), optional
	fsubMutex   sync.RWMutex
)

func addChannelDB(ch Channel) error {
	_, err := channelColl.UpdateOne(
		ctx,
		bson.M{"_id": ch.ID},
		bson.M{"$set": bson.M{"title": ch.Title, "username": ch.Username}},
		options.Update().SetUpsert(true),
	)
	return err
}

func removeChannelDB(id int64) error {
	_, err := channelColl.DeleteOne(ctx, bson.M{"_id": id})
	return err
}

func getChannelsDB() ([]Channel, error) {
	cursor, err := channelColl.Find(ctx, bson.M{})
	if err != nil {
		return nil, fmt.Errorf("failed to retrieve channels: %v", err)
	}
	defer cursor.Close(ctx)

	var channels []Channel
	if err = cursor.All(ctx, &channels); err != nil {
		return nil, fmt.Errorf("failed to decode channels: %v", err)
	}
	return channels, nil
}

// reloadFSubIDs rebuilds the in-memory force-sub list:
// channels from .env (FSUB_IDS) + channels added from the admin panel.
func reloadFSubIDs() error {
	channels, err := getChannelsDB()
	if err != nil {
		return err
	}

	seen := make(map[int64]bool)
	var ids []int64
	for _, id := range envFSubIds {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	for _, ch := range channels {
		if !seen[ch.ID] {
			seen[ch.ID] = true
			ids = append(ids, ch.ID)
		}
	}

	fsubMutex.Lock()
	FSubIds = ids
	fsubMutex.Unlock()
	return nil
}

// getFSubIDs returns a copy of the current force-sub channel list.
func getFSubIDs() []int64 {
	fsubMutex.RLock()
	defer fsubMutex.RUnlock()
	out := make([]int64, len(FSubIds))
	copy(out, FSubIds)
	return out
}
