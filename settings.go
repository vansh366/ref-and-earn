package main

import (
	"fmt"
	"log"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// India Standard Time, used for greetings and for showing times in the admin panel.
var istLoc = time.FixedZone("IST", 5*3600+1800)

var (
	settingsColl *mongo.Collection

	cfgMu          sync.RWMutex
	cfgReward      float64
	cfgBonus       float64
	cfgMinWithdraw float64
	cfgMaintenance bool
	cfgWdClosed    bool

	bannedMu  sync.RWMutex
	bannedSet = make(map[int64]bool)
)

// ---------- live settings (changed from the admin panel, saved in MongoDB) ----------

func getReward() float64 {
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	return cfgReward
}

func getBonus() float64 {
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	return cfgBonus
}

func getMinWithdraw() float64 {
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	return cfgMinWithdraw
}

func isMaintenance() bool {
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	return cfgMaintenance
}

func withdrawalsOpen() bool {
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	return !cfgWdClosed
}

func saveSetting(key string, value interface{}) error {
	_, err := settingsColl.UpdateOne(
		ctx,
		bson.M{"_id": "config"},
		bson.M{"$set": bson.M{key: value}},
		options.Update().SetUpsert(true),
	)
	return err
}

func setReward(v float64) error {
	if err := saveSetting("referral_reward", v); err != nil {
		return err
	}
	cfgMu.Lock()
	cfgReward = v
	cfgMu.Unlock()
	return nil
}

func setBonus(v float64) error {
	if err := saveSetting("joining_bonus", v); err != nil {
		return err
	}
	cfgMu.Lock()
	cfgBonus = v
	cfgMu.Unlock()
	return nil
}

func setMinWithdraw(v float64) error {
	if err := saveSetting("min_withdraw", v); err != nil {
		return err
	}
	cfgMu.Lock()
	cfgMinWithdraw = v
	cfgMu.Unlock()
	return nil
}

func setMaintenance(on bool) error {
	if err := saveSetting("maintenance", on); err != nil {
		return err
	}
	cfgMu.Lock()
	cfgMaintenance = on
	cfgMu.Unlock()
	return nil
}

func setWithdrawalsOpen(open bool) error {
	if err := saveSetting("withdrawals_closed", !open); err != nil {
		return err
	}
	cfgMu.Lock()
	cfgWdClosed = !open
	cfgMu.Unlock()
	return nil
}

// loadSettings starts from the .env defaults, then applies whatever the owner
// saved from the admin panel earlier.
func loadSettings(defReward, defBonus, defMin float64) {
	cfgMu.Lock()
	defer cfgMu.Unlock()

	cfgReward, cfgBonus, cfgMinWithdraw = defReward, defBonus, defMin

	var doc bson.M
	if err := settingsColl.FindOne(ctx, bson.M{"_id": "config"}).Decode(&doc); err != nil {
		return // nothing saved yet
	}

	if v, ok := doc["referral_reward"].(float64); ok && v > 0 {
		cfgReward = v
	}
	if v, ok := doc["joining_bonus"].(float64); ok && v >= 0 {
		cfgBonus = v
	}
	if v, ok := doc["min_withdraw"].(float64); ok && v > 0 {
		cfgMinWithdraw = v
	}
	if v, ok := doc["maintenance"].(bool); ok {
		cfgMaintenance = v
	}
	if v, ok := doc["withdrawals_closed"].(bool); ok {
		cfgWdClosed = v
	}
}

// ---------- banned users (kept in memory too, so every update can be checked fast) ----------

func loadBanned() {
	cursor, err := userColl.Find(ctx, bson.M{"banned": true})
	if err != nil {
		log.Printf("Failed to load banned users: %v", err)
		return
	}
	defer cursor.Close(ctx)

	var users []User
	if err := cursor.All(ctx, &users); err != nil {
		log.Printf("Failed to decode banned users: %v", err)
		return
	}

	bannedMu.Lock()
	defer bannedMu.Unlock()
	bannedSet = make(map[int64]bool)
	for _, u := range users {
		bannedSet[u.ID] = true
	}
}

func isBanned(id int64) bool {
	bannedMu.RLock()
	defer bannedMu.RUnlock()
	return bannedSet[id]
}

func setBanned(id int64, banned bool) error {
	res, err := userColl.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": bson.M{"banned": banned}})
	if err != nil {
		return fmt.Errorf("database error: %v", err)
	}
	if res.MatchedCount == 0 {
		return fmt.Errorf("user %d not found", id)
	}

	bannedMu.Lock()
	if banned {
		bannedSet[id] = true
	} else {
		delete(bannedSet, id)
	}
	bannedMu.Unlock()
	return nil
}

// blockReason returns a short message when this user must not use the bot
// right now (banned, or the bot is in maintenance mode). The owner is never blocked.
func blockReason(userID int64) string {
	if userID == OwnerID {
		return ""
	}
	if isBanned(userID) {
		return "🚫 You have been banned from using this bot."
	}
	if isMaintenance() {
		return "🔧 The bot is under maintenance. Please try again later."
	}
	return ""
}
