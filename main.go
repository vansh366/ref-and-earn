package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers/conversation"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers/filters/callbackquery"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	_ "github.com/joho/godotenv/autoload"
)

const (
	WITHDRAWAL = "Withdrawal"
	SetAcc     = "SetAccount"
)

var (
	WebhookURL     string
	Port           string
	MongoDBURI     string
	secretToken    string
	OwnerID        int64
	LoggerID       int64
	FSubIds        []int64
	ctx            = context.TODO()
	allowedUpdates = []string{"message", "callback_query"}
)

func main() {
	var err error
	token := os.Getenv("TOKEN")
	if token == "" {
		log.Fatal("TOKEN is not set")
	}

	OwnerID, err = strconv.ParseInt(os.Getenv("OWNER_ID"), 10, 64)
	if err != nil {
		log.Fatal("OWNER_ID is not set")
	}

	LoggerID, err = strconv.ParseInt(os.Getenv("LOGGER_ID"), 10, 64)
	if err != nil {
		log.Fatal("LOGGER_ID is not set")
	}

	// FSUB_IDS can hold many channels, comma separated: -1001111,-1002222,-1003333
	FSubIds, err = parseIDList(os.Getenv("FSUB_IDS"))
	if err != nil {
		log.Fatalf("FSUB_IDS is invalid: %v", err)
	}
	if len(FSubIds) == 0 {
		log.Println("FSUB_IDS is empty: add channels from the /admin panel")
	}

	// Default money settings from .env. Values saved from the admin panel
	// (stored in MongoDB) take priority over these.
	defReward := parseReward(os.Getenv("REFERRAL_REWARD"), 10)
	defBonus := parseAmount(os.Getenv("JOINING_BONUS"), 15)
	defMin := parseReward(os.Getenv("MIN_WITHDRAW"), 50)

	MongoDBURI = os.Getenv("MONGO_URI")

	secretToken = os.Getenv("SECRET_TOKEN")
	if secretToken == "" {
		secretToken = "OopsNoSECRET_TOKENFoundTimeToCallSherlock"
	}

	WebhookURL = os.Getenv("WEBHOOK_URL")
	Port = os.Getenv("PORT")

	clientOptions := options.Client().ApplyURI(MongoDBURI)
	client, err := mongo.Connect(ctx, clientOptions)
	if err != nil {
		log.Fatalf("Failed to connect to MongoDB: %v", err)
	}

	if err := client.Ping(ctx, nil); err != nil {
		log.Fatalf("Failed to ping MongoDB: %v", err)
	}

	fmt.Println("Connected to MongoDB")
	db := client.Database("tgreferearn")
	userColl = db.Collection("users")
	channelColl = db.Collection("channels")
	withdrawalColl = db.Collection("withdrawals")
	settingsColl = db.Collection("settings")

	loadSettings(defReward, defBonus, defMin)
	loadBanned()

	// channels from .env + channels saved from the /admin panel
	envFSubIds = append([]int64(nil), FSubIds...)
	if err := reloadFSubIDs(); err != nil {
		log.Printf("Failed to load force-sub channels: %v", err)
	}

	bot, err := gotgbot.NewBot(token, &gotgbot.BotOpts{
		BotClient: &gotgbot.BaseBotClient{
			Client: http.Client{},
			DefaultRequestOpts: &gotgbot.RequestOpts{
				Timeout: gotgbot.DefaultTimeout,
				APIURL:  gotgbot.DefaultAPIURL,
			},
		},
	})

	if err != nil {
		log.Fatal(err)
	}

	dispatcher := ext.NewDispatcher(&ext.DispatcherOpts{
		Error: func(b *gotgbot.Bot, ctx *ext.Context, err error) ext.DispatcherAction {
			log.Println("an error occurred while handling update:", err.Error())
			return ext.DispatcherActionNoop
		},
		MaxRoutines: ext.DefaultMaxRoutines,
	})

	// Group -1 runs before everything else: banned users and maintenance mode stop here.
	dispatcher.AddHandlerToGroup(handlers.NewMessage(func(msg *gotgbot.Message) bool {
		return msg.From != nil && blockReason(msg.From.Id) != ""
	}, blockedMessage), -1)
	dispatcher.AddHandlerToGroup(handlers.NewCallback(func(cq *gotgbot.CallbackQuery) bool {
		return blockReason(cq.From.Id) != ""
	}, blockedCallback), -1)

	dispatcher.AddHandler(handlers.NewCommand("start", start))
	dispatcher.AddHandler(handlers.NewCommand("help", help))
	dispatcher.AddHandler(handlers.NewCommand("info", info))
	dispatcher.AddHandler(handlers.NewCommand("add", addBalance))
	dispatcher.AddHandler(handlers.NewCommand("remove", removeBalanceCmd))
	dispatcher.AddHandler(handlers.NewCommand("upi", setUPICmd))
	dispatcher.AddHandler(handlers.NewCommand("stats", stats))
	dispatcher.AddHandler(handlers.NewCommand("broadcast", broadcast))
	dispatcher.AddHandler(handlers.NewCommand("admin", adminPanel))
	dispatcher.AddHandler(handlers.NewCommand("addchannel", addChannelCmd))

	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix("info"), infoCallback))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix("wallet"), walletCallback))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix("confirm_withdrawal"), confirmWithdrawal))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix("reject_withdrawal"), rejectWithdrawal))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix("copylink"), copyLink))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix("home"), home))

	// every admin panel button starts with "adm:"
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix("adm:"), adminCallback))

	dispatcher.AddHandler(handlers.NewConversation(
		[]ext.Handler{handlers.NewCallback(callbackquery.Prefix("withdraw"), withdrawal)},
		map[string][]ext.Handler{
			WITHDRAWAL: {handlers.NewMessage(onlyText, withdrawalAsk)},
		},
		&handlers.ConversationOpts{
			Exits:        []ext.Handler{handlers.NewCommand("cancel", cancel)},
			StateStorage: conversation.NewInMemoryStorage(conversation.KeyStrategySenderAndChat),
			AllowReEntry: true,
		},
	))

	dispatcher.AddHandler(handlers.NewConversation(
		[]ext.Handler{handlers.NewCallback(callbackquery.Prefix("setupi"), setUPI)},
		map[string][]ext.Handler{
			SetAcc: {handlers.NewMessage(onlyText, setUPIAsk)},
		},
		&handlers.ConversationOpts{
			Exits:        []ext.Handler{handlers.NewCommand("cancel", cancel)},
			StateStorage: conversation.NewInMemoryStorage(conversation.KeyStrategySenderAndChat),
			AllowReEntry: true,
		},
	))

	// /cancel for the admin panel (the conversations above handle it for normal users)
	dispatcher.AddHandler(handlers.NewCommand("cancel", cancelAdminCmd))

	// channel picked with the "Select Channel" button, and text typed by the owner
	dispatcher.AddHandler(handlers.NewMessage(chatSharedFilter, onChatShared))
	dispatcher.AddHandler(handlers.NewMessage(adminInputFilter, adminInput))

	updater := ext.NewUpdater(dispatcher, nil)

	if WebhookURL != "" && Port != "" {
		_, err := bot.SetWebhook(WebhookURL+token, &gotgbot.SetWebhookOpts{
			MaxConnections:     40,
			DropPendingUpdates: true,
			SecretToken:        secretToken,
			AllowedUpdates:     allowedUpdates,
		})

		if err != nil {
			panic("failed to set webhook: " + err.Error())
		}

		err = updater.StartWebhook(bot, token, ext.WebhookOpts{
			ListenAddr:  "0.0.0.0:" + Port,
			SecretToken: secretToken,
		})
		if err != nil {
			log.Fatal(err)
			return
		}
	} else {
		err = updater.StartPolling(bot, &ext.PollingOpts{
			DropPendingUpdates: true,
			GetUpdatesOpts: &gotgbot.GetUpdatesOpts{
				Timeout:        9,
				AllowedUpdates: allowedUpdates,
				RequestOpts: &gotgbot.RequestOpts{
					Timeout: time.Second * 10,
				},
			},
		})

		if err != nil {
			log.Fatal(err)
		}
	}

	log.Printf("%s has been started...\n", bot.User.Username)
	updater.Idle()
}

// /add <user_id> <amount>
func addBalance(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	user := ctx.EffectiveUser
	if user.Id != OwnerID {
		_, _ = msg.Reply(b, "❌ You are not authorized to use this command.", nil)
		return nil
	}

	args := ctx.Args()[1:]
	if len(args) < 2 {
		_, _ = msg.Reply(b, "❌ Invalid arguments.\n\nUsage: <code>/add &lt;user_id&gt; &lt;amount&gt;</code>", &gotgbot.SendMessageOpts{
			ParseMode: "HTML",
		})
		return nil
	}

	userId := stringToInt64(args[0])
	if userId <= 0 {
		_, _ = msg.Reply(b, "❌ Invalid user ID. Please enter a valid numeric user ID.", nil)
		return nil
	}

	amount, err := strconv.ParseFloat(args[1], 64)
	if err != nil || amount <= 0 {
		_, _ = msg.Reply(b, "❌ Invalid amount. Please enter a positive number.", nil)
		return nil
	}

	err = updateUserBalance(userId, amount)
	if err != nil {
		_, _ = msg.Reply(b, fmt.Sprintf("❌ Failed to update balance: %v", err), nil)
		return nil
	}

	userInfo, err := getUser(userId)
	if err != nil {
		_, _ = msg.Reply(b, "❌ Failed to retrieve updated user information.", nil)
		return nil
	}

	text := fmt.Sprintf(
		"✅ Successfully updated balance for user <b>%d</b>.\n\n"+
			"🔹 <b>Amount Added:</b> %.2f\n"+
			"💵 <b>New Balance:</b> %.2f",
		userId, amount, userInfo.Balance,
	)
	_, _ = msg.Reply(b, text, &gotgbot.SendMessageOpts{
		ParseMode: "HTML",
	})

	return nil
}

// /remove <user_id> <amount>
func removeBalanceCmd(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	user := ctx.EffectiveUser

	if user.Id != OwnerID {
		_, _ = msg.Reply(b, "❌ You are not authorized to use this command.", nil)
		return nil
	}

	args := ctx.Args()[1:]
	if len(args) < 2 {
		_, _ = msg.Reply(b, "❌ Invalid arguments.\n\nUsage: <code>/remove &lt;user_id&gt; &lt;amount&gt;</code>", &gotgbot.SendMessageOpts{
			ParseMode: "HTML",
		})
		return nil
	}

	userId := stringToInt64(args[0])
	if userId <= 0 {
		_, _ = msg.Reply(b, "❌ Invalid user ID. Please enter a valid numeric user ID.", nil)
		return nil
	}

	amount, err := strconv.ParseFloat(args[1], 64)
	if err != nil || amount <= 0 {
		_, _ = msg.Reply(b, "❌ Invalid amount. Please enter a positive number.", nil)
		return nil
	}

	_, err = removeBalance(userId, amount)
	if err != nil {
		_, _ = msg.Reply(b, fmt.Sprintf("❌ Failed to update balance: %v", err), nil)
		return nil
	}

	userInfo, err := getUser(userId)
	if err != nil {
		_, _ = msg.Reply(b, "❌ Failed to retrieve updated user information.", nil)
		return nil
	}

	text := fmt.Sprintf(
		"✅ Successfully updated balance for user <b>%d</b>.\n\n"+
			"🔹 <b>Amount Deducted:</b> %.2f\n"+
			"💵 <b>New Balance:</b> %.2f",
		userId, amount, userInfo.Balance,
	)
	_, _ = msg.Reply(b, text, &gotgbot.SendMessageOpts{
		ParseMode: "HTML",
	})

	return nil
}

// /stats
func stats(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	user := ctx.EffectiveUser
	if user.Id != OwnerID {
		_, _ = msg.Reply(b, "❌ You are not authorized to use this command.", nil)
		return nil
	}

	text, markup := statsView()
	replyInline(b, msg, text, markup)
	return nil
}

// /broadcast (reply to the message you want to send)
func broadcast(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	if msg.Chat.Type != "private" {
		return nil
	}

	if msg.From.Id != OwnerID {
		_, _ = msg.Reply(b, "You must be the owner to use this command.", nil)
		return nil
	}

	reply := ctx.EffectiveMessage.ReplyToMessage
	if reply == nil {
		_, err := ctx.EffectiveMessage.Reply(b, "❌ <b>Reply to a message to broadcast it</b>\n\nTip: the 📣 Broadcast option in /admin lets you send a message and confirm it first.", &gotgbot.SendMessageOpts{ParseMode: "HTML"})
		if err != nil {
			return fmt.Errorf("error while replying to user: %v", err)
		}
		return ext.EndGroups
	}

	button := &gotgbot.InlineKeyboardMarkup{}
	if reply.ReplyMarkup != nil {
		button.InlineKeyboard = reply.ReplyMarkup.InlineKeyboard
	}

	sent, failed := runBroadcast(b, ctx.EffectiveMessage.Chat.Id, reply.MessageId, button)

	_, err := ctx.EffectiveMessage.Reply(b, fmt.Sprintf("✅ <b>Broadcast finished</b>\n\n📬 Delivered: <b>%d</b>\n⚠️ Failed: <b>%d</b>", sent, failed), &gotgbot.SendMessageOpts{ParseMode: "HTML"})
	if err != nil {
		return err
	}

	return nil
}

// /cancel inside the user conversations (withdraw, set UPI)
func cancel(b *gotgbot.Bot, ctx *ext.Context) error {
	button := &gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{
				{
					Text:         "🏠 Home",
					CallbackData: "home",
				},
			},
		},
	}

	_, err := ctx.EffectiveMessage.Reply(b, "❌ <b>Cancelled</b>", &gotgbot.SendMessageOpts{
		ParseMode:   "html",
		ReplyMarkup: button,
	})

	if err != nil {
		return fmt.Errorf("failed to send cancel message: %w", err)
	}

	return handlers.EndConversation()
}
