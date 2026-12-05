package main

import (
	"errors"
	"fmt"
	"html"
	"log"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

const (
	wdPending  = "pending"
	wdPaid     = "paid"
	wdRejected = "rejected"
)

var (
	withdrawalColl      *mongo.Collection
	errAlreadyProcessed = errors.New("this withdrawal was already processed")
)

// Withdrawal is one withdrawal request. Every request is saved, so the admin
// can see the pending list and the history at any time.
type Withdrawal struct {
	ID        primitive.ObjectID `bson:"_id,omitempty"`
	UserID    int64              `bson:"user_id"`
	Name      string             `bson:"name"`
	Username  string             `bson:"username"`
	Amount    float64            `bson:"amount"`
	UPI       string             `bson:"upi"`
	Status    string             `bson:"status"`
	CreatedAt time.Time          `bson:"created_at"`
	UpdatedAt time.Time          `bson:"updated_at,omitempty"`
}

type WdTotals struct {
	PendingCount  int
	PendingAmount float64
	PaidCount     int
	PaidAmount    float64
	RejectedCount int
}

func createWithdrawal(w Withdrawal) (Withdrawal, error) {
	w.ID = primitive.NewObjectID()
	w.Status = wdPending
	w.CreatedAt = time.Now()
	if _, err := withdrawalColl.InsertOne(ctx, w); err != nil {
		return w, err
	}
	return w, nil
}

// finishWithdrawal moves a PENDING request to its final status in one atomic
// step. A second click on the same button finds nothing pending and gets
// errAlreadyProcessed, so money can never be refunded or paid twice.
func finishWithdrawal(id primitive.ObjectID, status string) (*Withdrawal, error) {
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var w Withdrawal
	err := withdrawalColl.FindOneAndUpdate(
		ctx,
		bson.M{"_id": id, "status": wdPending},
		bson.M{"$set": bson.M{"status": status, "updated_at": time.Now()}},
		opts,
	).Decode(&w)
	if err != nil {
		if err == mongo.ErrNoDocuments {
			return nil, errAlreadyProcessed
		}
		return nil, err
	}
	return &w, nil
}

func revertWithdrawal(id primitive.ObjectID) error {
	_, err := withdrawalColl.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": bson.M{"status": wdPending}})
	return err
}

func listPendingWithdrawals(limit int64) ([]Withdrawal, error) {
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: 1}}).SetLimit(limit)
	cursor, err := withdrawalColl.Find(ctx, bson.M{"status": wdPending}, opts)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)

	var list []Withdrawal
	if err := cursor.All(ctx, &list); err != nil {
		return nil, err
	}
	return list, nil
}

func listFinishedWithdrawals(limit int64) ([]Withdrawal, error) {
	opts := options.Find().SetSort(bson.D{{Key: "updated_at", Value: -1}}).SetLimit(limit)
	cursor, err := withdrawalColl.Find(ctx, bson.M{"status": bson.M{"$ne": wdPending}}, opts)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)

	var list []Withdrawal
	if err := cursor.All(ctx, &list); err != nil {
		return nil, err
	}
	return list, nil
}

func countPendingWithdrawals() int64 {
	n, err := withdrawalColl.CountDocuments(ctx, bson.M{"status": wdPending})
	if err != nil {
		return 0
	}
	return n
}

func withdrawalTotals() WdTotals {
	var t WdTotals
	cursor, err := withdrawalColl.Find(ctx, bson.M{})
	if err != nil {
		return t
	}
	defer cursor.Close(ctx)

	var all []Withdrawal
	if err := cursor.All(ctx, &all); err != nil {
		return t
	}

	for _, w := range all {
		switch w.Status {
		case wdPending:
			t.PendingCount++
			t.PendingAmount += w.Amount
		case wdPaid:
			t.PaidCount++
			t.PaidAmount += w.Amount
		case wdRejected:
			t.RejectedCount++
		}
	}
	return t
}

// processWithdrawal marks a request as paid or rejected. A rejected request is
// refunded to the user's wallet. The user is told about the result.
func processWithdrawal(b *gotgbot.Bot, id primitive.ObjectID, approve bool) (*Withdrawal, error) {
	status := wdPaid
	if !approve {
		status = wdRejected
	}

	w, err := finishWithdrawal(id, status)
	if err != nil {
		return nil, err
	}

	if !approve {
		if err := updateUserBalance(w.UserID, w.Amount); err != nil {
			log.Printf("Failed to refund user %d: %v", w.UserID, err)
			_ = revertWithdrawal(id) // keep it pending so it can be tried again
			return nil, fmt.Errorf("refund failed, the request is still pending")
		}
	}

	var text string
	if approve {
		text = fmt.Sprintf(
			"🎉 <b>Withdrawal Approved!</b>\n\n"+
				"✅ Your withdrawal request has been approved and paid.\n"+
				"💸 Amount: <b>%s</b>\n🆔 UPI ID: <code>%s</code>\n\n"+
				"Thank you for trusting us! 🚀",
			money(w.Amount), html.EscapeString(w.UPI))
	} else {
		text = fmt.Sprintf(
			"❌ <b>Withdrawal Rejected</b>\n\n"+
				"💸 <b>%s</b> has been added back to your wallet.\n\n"+
				"If you have any questions, please contact Support.",
			money(w.Amount))
	}

	_, _ = b.SendMessage(w.UserID, text, &gotgbot.SendMessageOpts{
		ParseMode: "HTML",
		ReplyMarkup: gotgbot.InlineKeyboardMarkup{
			InlineKeyboard: [][]gotgbot.InlineKeyboardButton{homeRow()},
		},
	})

	return w, nil
}
