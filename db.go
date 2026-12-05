package main

import (
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// User represents the structure of a user document in MongoDB
type User struct {
	ID            int64     `bson:"_id,omitempty" json:"_id,omitempty"`
	Referrer      int64     `bson:"referrer,omitempty" json:"referrer,omitempty"`
	ReferredUsers []int64   `bson:"referred_users,omitempty" json:"referred_users,omitempty"`
	AccNo         int64     `bson:"acc_no,omitempty" json:"acc_no,omitempty"`
	UPI           string    `bson:"upi,omitempty" json:"upi,omitempty"`
	Balance       float64   `bson:"balance,omitempty" json:"balance,omitempty"`
	Name          string    `bson:"name,omitempty" json:"name,omitempty"`
	Username      string    `bson:"username,omitempty" json:"username,omitempty"`
	Banned        bool      `bson:"banned,omitempty" json:"banned,omitempty"`
	JoinedAt      time.Time `bson:"joined_at,omitempty" json:"joined_at,omitempty"`
}

var userColl *mongo.Collection

func addUser(user User) error {
	filter := bson.M{"_id": user.ID}

	count, err := userColl.CountDocuments(ctx, filter)
	if err != nil {
		return fmt.Errorf("failed to check user existence: %v", err)
	}

	if count > 0 {
		return fmt.Errorf("user with ID %d already exists", user.ID)
	}

	_, err = userColl.InsertOne(ctx, user)
	if err != nil {
		return fmt.Errorf("failed to add user: %v", err)
	}

	return nil
}

// referUser saves a new user who came from a referral link and records him
// in the referrer's list. newUser.Referrer must already be set.
func referUser(newUser User) error {
	referrer := User{}
	err := userColl.FindOne(ctx, bson.M{"_id": newUser.Referrer}).Decode(&referrer)
	if err != nil {
		return fmt.Errorf("referrer with ID %d does not exist", newUser.Referrer)
	}

	err = addUser(newUser)
	if err != nil {
		return err
	}

	_, err = userColl.UpdateOne(ctx, bson.M{"_id": newUser.Referrer}, bson.M{"$push": bson.M{"referred_users": newUser.ID}})
	if err != nil {
		return fmt.Errorf("failed to update referrer's referred users: %v", err)
	}
	return nil
}

func getUser(userID int64) (*User, error) {
	user := User{}
	err := userColl.FindOne(ctx, bson.M{"_id": userID}).Decode(&user)
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func updateUserProfile(userID int64, name, username string) {
	_, _ = userColl.UpdateOne(ctx, bson.M{"_id": userID}, bson.M{"$set": bson.M{"name": name, "username": username}})
}

func updateUserBalance(userID int64, amount float64) error {
	_, err := userColl.UpdateOne(ctx, bson.M{"_id": userID}, bson.M{"$inc": bson.M{"balance": amount}})
	if err != nil {
		return fmt.Errorf("failed to update balance for user %d: %v", userID, err)
	}
	return nil
}

func removeBalance(userID int64, amount float64) (float64, error) {
	if amount <= 0 {
		return 0, fmt.Errorf("amount to remove must be greater than zero")
	}

	filter := bson.M{"_id": userID}
	update := bson.M{"$inc": bson.M{"balance": -amount}}
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var updatedUser User
	err := userColl.FindOneAndUpdate(ctx, filter, update, opts).Decode(&updatedUser)
	if err != nil {
		if err == mongo.ErrNoDocuments {
			return 0, fmt.Errorf("user with ID %d does not exist", userID)
		}
		return 0, fmt.Errorf("failed to update balance: %v", err)
	}

	if updatedUser.Balance < 0 {
		_, rollbackErr := userColl.UpdateOne(ctx, filter, bson.M{"$inc": bson.M{"balance": amount}})
		if rollbackErr != nil {
			return 0, fmt.Errorf("balance went negative, rollback failed: %v", rollbackErr)
		}
		return 0, fmt.Errorf("insufficient balance for user %d", userID)
	}

	return updatedUser.Balance, nil
}

func updateUserUPI(userID int64, upi string) error {
	_, err := userColl.UpdateOne(ctx, bson.M{"_id": userID}, bson.M{"$set": bson.M{"upi": upi}})
	if err != nil {
		return fmt.Errorf("failed to update upi for user %d: %v", userID, err)
	}
	return nil
}

func getAllUsers() ([]User, error) {
	cursor, err := userColl.Find(ctx, bson.M{})
	if err != nil {
		return nil, fmt.Errorf("failed to retrieve users: %v", err)
	}
	defer cursor.Close(ctx)

	var users []User
	if err = cursor.All(ctx, &users); err != nil {
		return nil, fmt.Errorf("failed to decode users: %v", err)
	}
	return users, nil
}

func countUsers() int64 {
	n, err := userColl.CountDocuments(ctx, bson.M{})
	if err != nil {
		return 0
	}
	return n
}

// getRecentUsers returns the newest users first (only users who have a join date).
func getRecentUsers(limit int64) ([]User, error) {
	opts := options.Find().SetSort(bson.D{{Key: "joined_at", Value: -1}}).SetLimit(limit)
	cursor, err := userColl.Find(ctx, bson.M{"joined_at": bson.M{"$exists": true}}, opts)
	if err != nil {
		return nil, fmt.Errorf("failed to retrieve users: %v", err)
	}
	defer cursor.Close(ctx)

	var users []User
	if err = cursor.All(ctx, &users); err != nil {
		return nil, fmt.Errorf("failed to decode users: %v", err)
	}
	return users, nil
}

func getBannedUsers(limit int64) ([]User, error) {
	opts := options.Find().SetLimit(limit)
	cursor, err := userColl.Find(ctx, bson.M{"banned": true}, opts)
	if err != nil {
		return nil, fmt.Errorf("failed to retrieve users: %v", err)
	}
	defer cursor.Close(ctx)

	var users []User
	if err = cursor.All(ctx, &users); err != nil {
		return nil, fmt.Errorf("failed to decode users: %v", err)
	}
	return users, nil
}
