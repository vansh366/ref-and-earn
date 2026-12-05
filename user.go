package main

import (
	"fmt"
	"html"
	"log"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers"
)

// UPI IDs look like name@bank (we compare in lower case)
var upiRegex = regexp.MustCompile(`^[a-z0-9._-]{2,256}@[a-z0-9]{2,64}$`)

// onlyText lets normal text through but not /commands.
func onlyText(msg *gotgbot.Message) bool {
	return msg.Text != "" && !strings.HasPrefix(msg.Text, "/")
}

func money(v float64) string {
	return fmt.Sprintf("₹%.2f", v)
}

// greeting changes with the time of day in India (IST).
func greeting() string {
	hour := time.Now().In(istLoc).Hour()
	switch {
	case hour >= 5 && hour < 12:
		return "Good Morning 🌅"
	case hour >= 12 && hour < 17:
		return "Good Afternoon ☀️"
	case hour >= 17 && hour < 21:
		return "Good Evening 🌆"
	default:
		return "Hello 🌙"
	}
}

func referLink(b *gotgbot.Bot, userID int64) string {
	return fmt.Sprintf("https://t.me/%s?start=%d", b.User.Username, userID)
}

func shareURL(b *gotgbot.Bot, userID int64) string {
	text := fmt.Sprintf("🎁 Earn money with this bot! Join using my link and get a %s joining bonus 👇", money(getBonus()))
	return fmt.Sprintf("https://t.me/share/url?url=%s&text=%s", url.QueryEscape(referLink(b, userID)), url.QueryEscape(text))
}

func homeRow() []gotgbot.InlineKeyboardButton {
	return []gotgbot.InlineKeyboardButton{{Text: "🏠 Home", CallbackData: "home"}}
}

func mainMenu(b *gotgbot.Bot, userID int64) gotgbot.InlineKeyboardMarkup {
	return gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{
				{Text: "🔗 Share & Earn", Url: shareURL(b, userID)},
				{Text: "📋 Copy Link", CallbackData: "copylink"},
			},
			{
				{Text: "💼 Wallet", CallbackData: fmt.Sprintf("wallet.%d", userID)},
				{Text: "💸 Withdraw", CallbackData: fmt.Sprintf("withdraw.%d", userID)},
			},
			{
				{Text: "ℹ️ Info", CallbackData: fmt.Sprintf("info.%d", userID)},
				{Text: "👤 Support", Url: fmt.Sprintf("tg://user?id=%d", OwnerID)},
			},
		},
	}
}

func welcomeBack(name string, u *User) string {
	return fmt.Sprintf(
		"%s, <b>%s</b>! 👋\n"+
			"Welcome back.\n\n"+
			"💰 <b>Balance:</b> %s\n"+
			"🤝 <b>Referred Users:</b> %d\n\n"+
			"🚀 Earn <b>%s</b> for every referral.\n"+
			"💸 Minimum withdrawal: <b>%s</b>",
		greeting(), html.EscapeString(name), money(u.Balance), len(u.ReferredUsers), money(getReward()), money(getMinWithdraw()))
}

func welcomeNew(name string, balance float64) string {
	bonusLine := ""
	if getBonus() > 0 {
		bonusLine = fmt.Sprintf("🎁 A <b>joining bonus of %s</b> has been added to your wallet!\n\n", money(getBonus()))
	}

	return fmt.Sprintf(
		"🎉 %s, <b>%s</b>!\n"+
			"Welcome to the <b>Refer &amp; Earn Bot</b>! 🙏\n\n"+
			"%s"+
			"💰 <b>Balance:</b> %s\n"+
			"🤝 <b>Referred Users:</b> 0\n\n"+
			"🔗 Share your link with friends and earn <b>%s</b> for every referral.\n"+
			"💸 Minimum withdrawal: <b>%s</b> (via UPI)",
		greeting(), html.EscapeString(name), bonusLine, money(balance), money(getReward()), money(getMinWithdraw()))
}

func infoText(u *User) string {
	upi := "Not set"
	if u.UPI != "" {
		upi = html.EscapeString(u.UPI)
	}

	return fmt.Sprintf(
		"👤 <b>User Information</b>\n\n"+
			"🔹 <b>User ID:</b> <code>%d</code>\n"+
			"🔗 <b>Referrer ID:</b> %d\n"+
			"🤝 <b>Referred Users:</b> %d\n"+
			"💰 <b>Balance:</b> %s\n"+
			"🆔 <b>UPI ID:</b> %s",
		u.ID, u.Referrer, len(u.ReferredUsers), money(u.Balance), upi)
}

// /start
func start(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	user := ctx.EffectiveUser
	args := ctx.Args()[1:]

	userArgs := ""
	if len(args) > 0 {
		userArgs = args[0]
	}

	isMember, err := fSub(b, user.Id, userArgs)
	if err != nil {
		_, _ = msg.Reply(b, "❌ Something went wrong. Please try again in a little while.", nil)
		return fmt.Errorf("start: %v", err)
	}

	if !isMember {
		return ext.EndGroups
	}

	opts := &gotgbot.SendMessageOpts{
		ReplyMarkup: mainMenu(b, user.Id),
		ParseMode:   "HTML",
		LinkPreviewOptions: &gotgbot.LinkPreviewOptions{
			IsDisabled: true,
		},
	}

	existingUser, err := getUser(user.Id)
	if err != nil && err.Error() != "mongo: no documents in result" {
		log.Printf("Failed to fetch user: %v", err)
		_, _ = msg.Reply(b, "❌ Something went wrong. Please press /start again in a little while.", nil)
		return nil
	}

	if existingUser != nil {
		updateUserProfile(user.Id, user.FirstName, user.Username)
		_, _ = msg.Reply(b, welcomeBack(user.FirstName, existingUser), opts)
		return nil
	}

	// A wrong or old referral link should never stop someone from joining.
	var referrerID int64
	if len(args) > 0 {
		id, parseErr := strconv.ParseInt(strings.TrimSpace(args[0]), 10, 64)
		if parseErr == nil && id > 0 && id != user.Id {
			if _, getErr := getUser(id); getErr == nil {
				referrerID = id
			}
		}
	}

	newUser := User{
		ID:       user.Id,
		Name:     user.FirstName,
		Username: user.Username,
		Balance:  getBonus(),
		JoinedAt: time.Now(),
	}

	if referrerID != 0 {
		newUser.Referrer = referrerID
		err = referUser(newUser)
		if err != nil {
			log.Printf("Failed to refer user: %v", err)
			_, _ = msg.Reply(b, "⚠️ Your referral could not be registered. Please press /start again.", nil)
			return nil
		}

		err = updateUserBalance(referrerID, getReward())
		if err != nil {
			log.Printf("Failed to update referrer's balance: %v", err)
		} else {
			_, _ = b.SendMessage(referrerID, fmt.Sprintf(
				"🎉 <b>Congratulations! Referral Successful!</b>\n\n"+
					"👤 <b>%s</b> joined using your link.\n"+
					"💵 <b>%s</b> has been added to your wallet! 🚀\n\n"+
					"Keep sharing your link and keep earning.",
				html.EscapeString(user.FirstName), money(getReward())), &gotgbot.SendMessageOpts{
				ParseMode: "HTML",
			})
		}
	} else {
		err = addUser(newUser)
		if err != nil {
			log.Printf("Failed to add user: %v", err)
			_, _ = msg.Reply(b, "❌ Registration failed. Please press /start again in a little while.", nil)
			return nil
		}
	}

	_, _ = msg.Reply(b, welcomeNew(user.FirstName, newUser.Balance), opts)
	return nil
}

// /help
func help(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage

	text := "<b>🤖 Bot Commands</b>\n\n" +
		"/start - 🚀 Start the bot\n" +
		"/help - 📖 Show this help message\n" +
		"/info - ℹ️ See your information\n" +
		"/upi - 🆔 Set or change your UPI ID\n\n" +
		"💡 <b>How to earn?</b>\n" +
		fmt.Sprintf("1️⃣ Tap <b>Copy Link</b> and send your link to friends\n"+
			"2️⃣ You get <b>%s</b> for every friend who joins\n"+
			"3️⃣ Your friend also gets a <b>%s</b> joining bonus\n"+
			"4️⃣ Withdraw via UPI once your balance reaches <b>%s</b>\n", money(getReward()), money(getBonus()), money(getMinWithdraw()))

	if ctx.EffectiveUser.Id == OwnerID {
		text += "\n<b>🔸 Owner Commands</b>\n" +
			"/admin - 🛠 Admin panel (18 options)\n" +
			"/addchannel &lt;id&gt; - ➕ Add a channel by ID\n" +
			"/add &lt;user_id&gt; &lt;amount&gt; - ➕ Add balance\n" +
			"/remove &lt;user_id&gt; &lt;amount&gt; - ➖ Remove balance\n" +
			"/stats - 📊 Bot statistics\n" +
			"/broadcast - 📢 Reply to a message to send it to everyone\n" +
			"/info &lt;user_id&gt; - 🔎 Info about a user\n" +
			"/cancel - ❌ Cancel the current admin action\n"
	}

	_, _ = msg.Reply(b, text, &gotgbot.SendMessageOpts{
		ParseMode: "HTML",
		ReplyMarkup: gotgbot.InlineKeyboardMarkup{
			InlineKeyboard: [][]gotgbot.InlineKeyboardButton{homeRow()},
		},
	})

	return nil
}

// /info  (the owner can add a user ID, everybody else only sees their own info)
func info(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	user := ctx.EffectiveUser
	args := ctx.Args()[1:]

	userID := user.Id
	if user.Id == OwnerID && len(args) > 0 {
		userID = stringToInt64(args[0])
	}

	userInfo, err := getUser(userID)
	if err != nil {
		_, _ = msg.Reply(b, "❌ User not found. Please press /start first.", nil)
		return nil
	}

	_, _ = msg.Reply(b, infoText(userInfo), &gotgbot.SendMessageOpts{
		ParseMode: "HTML",
		ReplyMarkup: gotgbot.InlineKeyboardMarkup{
			InlineKeyboard: [][]gotgbot.InlineKeyboardButton{homeRow()},
		},
	})
	return nil
}

// button: info.<id>
func infoCallback(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	query := ctx.CallbackQuery
	user := ctx.EffectiveUser

	userInfo, err := getUser(user.Id)
	if err != nil {
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
			Text:      "❌ User not found. Please press /start first.",
			ShowAlert: true,
		})
		return nil
	}

	_, _ = query.Answer(b, nil)
	_, _, _ = msg.EditText(b, infoText(userInfo), &gotgbot.EditMessageTextOpts{
		ParseMode: "HTML",
		ReplyMarkup: gotgbot.InlineKeyboardMarkup{
			InlineKeyboard: [][]gotgbot.InlineKeyboardButton{homeRow()},
		},
	})
	return nil
}

// button: wallet.<id>
func walletCallback(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	query := ctx.CallbackQuery
	user := ctx.EffectiveUser

	userInfo, err := getUser(user.Id)
	if err != nil {
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
			Text:      "❌ User not found. Please press /start first.",
			ShowAlert: true,
		})
		return nil
	}

	upiText := "Not set ❌"
	upiButton := "🆔 Set UPI ID"
	if userInfo.UPI != "" {
		upiText = fmt.Sprintf("<code>%s</code>", html.EscapeString(userInfo.UPI))
		upiButton = "✏️ Change UPI ID"
	}

	button := gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{
				{Text: upiButton, CallbackData: "setupi"},
			},
			{
				{Text: "💸 Withdraw", CallbackData: fmt.Sprintf("withdraw.%d", user.Id)},
				{Text: "🏠 Home", CallbackData: "home"},
			},
		},
	}

	response := fmt.Sprintf(
		"💼 <b>Wallet</b>\n\n"+
			"💰 <b>Balance:</b> %s\n"+
			"🤝 <b>Referred Users:</b> %d\n"+
			"🆔 <b>UPI ID:</b> %s\n\n"+
			"💸 Minimum withdrawal: <b>%s</b>",
		money(userInfo.Balance), len(userInfo.ReferredUsers), upiText, money(getMinWithdraw()))

	_, _ = query.Answer(b, nil)
	_, _, _ = msg.EditText(b, response, &gotgbot.EditMessageTextOpts{
		ReplyMarkup: button,
		ParseMode:   "HTML",
	})
	return nil
}

// button: home
func home(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	query := ctx.CallbackQuery
	user := ctx.EffectiveUser

	existingUser, err := getUser(user.Id)
	if err != nil {
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
			Text:      "❌ Please press /start first.",
			ShowAlert: true,
		})
		return nil
	}

	_, _ = query.Answer(b, nil)
	_, _, _ = msg.EditText(b, welcomeBack(user.FirstName, existingUser), &gotgbot.EditMessageTextOpts{
		ParseMode:   "HTML",
		ReplyMarkup: mainMenu(b, user.Id),
	})
	return nil
}

// button: copylink  (sends the link as text, tap on it to copy)
func copyLink(b *gotgbot.Bot, ctx *ext.Context) error {
	query := ctx.CallbackQuery
	user := ctx.EffectiveUser

	_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
		Text: "Link sent below 👇",
	})

	text := fmt.Sprintf(
		"🔗 <b>Your Referral Link</b>\n\n"+
			"<code>%s</code>\n\n"+
			"👆 Tap the link to copy it, then send it to your friends.\n\n"+
			"💰 You earn <b>%s</b> for every friend who joins.\n"+
			"🎁 Your friend also gets a <b>%s</b> joining bonus.",
		referLink(b, user.Id), money(getReward()), money(getBonus()))

	_, err := b.SendMessage(user.Id, text, &gotgbot.SendMessageOpts{
		ParseMode: "HTML",
		LinkPreviewOptions: &gotgbot.LinkPreviewOptions{
			IsDisabled: true,
		},
		ReplyMarkup: gotgbot.InlineKeyboardMarkup{
			InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
				{
					{Text: "🔗 Share & Earn", Url: shareURL(b, user.Id)},
				},
				homeRow(),
			},
		},
	})
	if err != nil {
		log.Printf("Failed to send referral link: %v", CustomError(err))
	}
	return nil
}

// button: setupi  (starts the "send your UPI ID" conversation)
func setUPI(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	query := ctx.CallbackQuery
	user := ctx.EffectiveUser

	if _, err := getUser(user.Id); err != nil {
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
			Text:      "❌ User not found. Please press /start first.",
			ShowAlert: true,
		})
		return handlers.EndConversation()
	}

	_, _ = query.Answer(b, nil)

	_, _, err := msg.EditText(b,
		"🆔 <b>Set your UPI ID</b>\n\n"+
			"Send your UPI ID, for example <code>name@okaxis</code> or <code>9876543210@ybl</code>.\n\n"+
			"⚠️ Type it carefully, your payment will be sent to this UPI ID.\n"+
			"To cancel, press /cancel.",
		&gotgbot.EditMessageTextOpts{ParseMode: "HTML"})
	if err != nil {
		log.Printf("Error while editing message: %v", err)
		_, _ = msg.Reply(b, "❌ Something went wrong. Please try again.", nil)
		return handlers.EndConversation()
	}

	return handlers.NextConversationState(SetAcc)
}

// the UPI ID typed by the user
func setUPIAsk(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	user := ctx.EffectiveUser

	upi := strings.ToLower(strings.TrimSpace(msg.Text))
	if !upiRegex.MatchString(upi) {
		_, _ = msg.Reply(b,
			"❌ That does not look like a valid UPI ID.\n\n"+
				"Correct format: <code>name@bank</code> (for example <code>rahul@okaxis</code>).\n"+
				"Send it again or press /cancel.",
			&gotgbot.SendMessageOpts{ParseMode: "HTML"})
		return nil
	}

	if err := updateUserUPI(user.Id, upi); err != nil {
		log.Printf("Error while setting UPI for user %d: %v", user.Id, err)
		_, _ = msg.Reply(b, "❌ Something went wrong. Please try again.", nil)
		return handlers.EndConversation()
	}

	_, _ = msg.Reply(b,
		fmt.Sprintf("✅ <b>UPI ID saved!</b>\n\n🆔 <code>%s</code>\n\nYou can now withdraw.", html.EscapeString(upi)),
		&gotgbot.SendMessageOpts{
			ParseMode: "HTML",
			ReplyMarkup: gotgbot.InlineKeyboardMarkup{
				InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
					{
						{Text: "💸 Withdraw", CallbackData: fmt.Sprintf("withdraw.%d", user.Id)},
					},
					homeRow(),
				},
			},
		})
	return handlers.EndConversation()
}

// /upi <id>  (quick way to set or see the UPI ID)
func setUPICmd(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	user := ctx.EffectiveUser
	args := ctx.Args()[1:]

	userInfo, err := getUser(user.Id)
	if err != nil {
		_, _ = msg.Reply(b, "❌ Please press /start first.", nil)
		return nil
	}

	if len(args) < 1 {
		current := "Not set"
		if userInfo.UPI != "" {
			current = fmt.Sprintf("<code>%s</code>", html.EscapeString(userInfo.UPI))
		}
		_, _ = msg.Reply(b,
			"🆔 <b>Your UPI ID:</b> "+current+"\n\n"+
				"To set or change it, send:\n<code>/upi name@bank</code>",
			&gotgbot.SendMessageOpts{ParseMode: "HTML"})
		return nil
	}

	upi := strings.ToLower(strings.TrimSpace(args[0]))
	if !upiRegex.MatchString(upi) {
		_, _ = msg.Reply(b,
			"❌ That does not look like a valid UPI ID.\n\nCorrect format: <code>/upi name@bank</code>",
			&gotgbot.SendMessageOpts{ParseMode: "HTML"})
		return nil
	}

	if err = updateUserUPI(user.Id, upi); err != nil {
		log.Printf("Error while setting UPI for user %d: %v", user.Id, err)
		_, _ = msg.Reply(b, "❌ Something went wrong. Please try again.", nil)
		return nil
	}

	_, _ = msg.Reply(b,
		fmt.Sprintf("✅ <b>UPI ID saved!</b>\n\n🆔 <code>%s</code>", html.EscapeString(upi)),
		&gotgbot.SendMessageOpts{ParseMode: "HTML"})
	return nil
}

// button: withdraw.<id>
func withdrawal(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	query := ctx.CallbackQuery
	user := ctx.EffectiveUser

	userInfo, err := getUser(user.Id)
	if err != nil {
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
			Text:      "❌ User not found. Please press /start first.",
			ShowAlert: true,
		})
		return nil
	}

	if !withdrawalsOpen() {
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
			Text:      "⏸ Withdrawals are temporarily closed. Please try again later.",
			ShowAlert: true,
		})
		return nil
	}

	if userInfo.UPI == "" {
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
			Text:      "❌ Please set your UPI ID first.",
			ShowAlert: true,
		})
		_, _, _ = msg.EditText(b,
			"🆔 <b>Set your UPI ID first</b>\n\nA UPI ID is required to withdraw.",
			&gotgbot.EditMessageTextOpts{
				ParseMode: "HTML",
				ReplyMarkup: gotgbot.InlineKeyboardMarkup{
					InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
						{
							{Text: "🆔 Set UPI ID", CallbackData: "setupi"},
						},
						homeRow(),
					},
				},
			})
		return nil
	}

	if userInfo.Balance < getMinWithdraw() {
		referrals := int(math.Ceil((getMinWithdraw() - userInfo.Balance) / getReward()))
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
			Text:      fmt.Sprintf("❌ Minimum withdrawal is %s.", money(getMinWithdraw())),
			ShowAlert: true,
		})
		_, _, _ = msg.EditText(b,
			fmt.Sprintf("❌ <b>You cannot withdraw yet</b>\n\n"+
				"💰 Your balance: <b>%s</b>\n"+
				"💸 Minimum withdrawal: <b>%s</b>\n\n"+
				"🤝 Just <b>%d</b> more referral(s) to unlock withdrawal! 🚀",
				money(userInfo.Balance), money(getMinWithdraw()), referrals),
			&gotgbot.EditMessageTextOpts{
				ParseMode: "HTML",
				ReplyMarkup: gotgbot.InlineKeyboardMarkup{
					InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
						{
							{Text: "🔗 Share & Earn", Url: shareURL(b, user.Id)},
							{Text: "📋 Copy Link", CallbackData: "copylink"},
						},
						homeRow(),
					},
				},
			})
		return nil
	}

	_, _ = query.Answer(b, nil)

	_, _, err = msg.EditText(b,
		fmt.Sprintf("💸 <b>Withdraw</b>\n\n"+
			"💰 Balance: <b>%s</b>\n"+
			"🆔 UPI ID: <code>%s</code>\n\n"+
			"How much do you want to withdraw? Send the amount as a number.\n"+
			"Minimum <b>%s</b>, maximum <b>%s</b>.\n\n"+
			"To cancel, press /cancel.",
			money(userInfo.Balance), html.EscapeString(userInfo.UPI), money(getMinWithdraw()), money(userInfo.Balance)),
		&gotgbot.EditMessageTextOpts{ParseMode: "HTML"})
	if err != nil {
		log.Printf("Error while editing message: %v", err)
		_, _ = msg.Reply(b, "❌ Something went wrong. Please try again.", nil)
		return handlers.EndConversation()
	}

	return handlers.NextConversationState(WITHDRAWAL)
}

// the withdrawal amount typed by the user
func withdrawalAsk(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	user := ctx.EffectiveUser

	if !withdrawalsOpen() {
		_, _ = msg.Reply(b, "⏸ Withdrawals are temporarily closed. Please try again later.", nil)
		return handlers.EndConversation()
	}

	text := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(msg.GetText()), "₹"))
	amount, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(amount) || math.IsInf(amount, 0) {
		_, _ = msg.Reply(b, "❌ Send the amount as a number, like 50 or 75.5\nTo cancel, press /cancel.", nil)
		return handlers.NextConversationState(WITHDRAWAL)
	}
	amount = math.Round(amount*100) / 100

	userInfo, err := getUser(user.Id)
	if err != nil {
		_, _ = msg.Reply(b, "❌ User not found. Please press /start first.", nil)
		return handlers.EndConversation()
	}

	if userInfo.UPI == "" {
		_, _ = msg.Reply(b, "❌ Please set your UPI ID first: /upi name@bank", nil)
		return handlers.EndConversation()
	}

	if amount < getMinWithdraw() {
		_, _ = msg.Reply(b, fmt.Sprintf("❌ Minimum withdrawal is %s. Send a bigger amount or press /cancel.", money(getMinWithdraw())), nil)
		return handlers.NextConversationState(WITHDRAWAL)
	}

	if amount > userInfo.Balance {
		_, _ = msg.Reply(b, fmt.Sprintf("❌ Not enough balance. Your balance is %s. Send a smaller amount or press /cancel.", money(userInfo.Balance)), nil)
		return handlers.NextConversationState(WITHDRAWAL)
	}

	_, err = removeBalance(user.Id, amount)
	if err != nil {
		_, _ = msg.Reply(b, "❌ Your withdrawal request could not be placed. Please try again in a little while.", nil)
		log.Printf("Failed to remove balance for user %d: %v", user.Id, err)
		return handlers.EndConversation()
	}

	w, err := createWithdrawal(Withdrawal{
		UserID:   user.Id,
		Name:     user.FirstName,
		Username: user.Username,
		Amount:   amount,
		UPI:      userInfo.UPI,
	})
	if err != nil {
		if refundErr := updateUserBalance(user.Id, amount); refundErr != nil {
			log.Printf("Failed to refund user %d: %v", user.Id, refundErr)
		}
		log.Printf("Failed to save withdrawal for user %d: %v", user.Id, err)
		_, _ = msg.Reply(b, "❌ Your withdrawal request could not be placed. Your balance is safe. Please try again.", nil)
		return handlers.EndConversation()
	}

	hexID := w.ID.Hex()
	buttons := gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{
				{Text: "✅ Mark as Paid", CallbackData: "adm:wpay:" + hexID},
			},
			{
				{Text: "❌ Reject & Refund", CallbackData: "adm:wrej:" + hexID},
			},
		},
	}

	username := ""
	if user.Username != "" {
		username = " (@" + html.EscapeString(user.Username) + ")"
	}

	loggerMsg := fmt.Sprintf(
		"💰 <b>Withdrawal Request</b>\n\n"+
			"👤 <b>%s</b>%s\n"+
			"🔹 User ID: <code>%d</code>\n"+
			"💸 Amount: <b>%s</b>\n"+
			"🆔 UPI ID: <code>%s</code>\n\n"+
			"Pay the user by UPI first, then press <b>Mark as Paid</b>.",
		html.EscapeString(user.FirstName), username, user.Id, money(amount), html.EscapeString(userInfo.UPI))

	_, err = b.SendMessage(LoggerID, loggerMsg, &gotgbot.SendMessageOpts{ReplyMarkup: buttons, ParseMode: "HTML"})
	if err != nil {
		// the request never reached the owner, so close it and give the money back
		_, _ = finishWithdrawal(w.ID, wdRejected)
		if refundErr := updateUserBalance(user.Id, amount); refundErr != nil {
			log.Printf("Failed to refund user %d: %v", user.Id, refundErr)
		}
		log.Printf("Failed to send withdrawal request to logger: %v", CustomError(err))
		_, _ = msg.Reply(b, "❌ Your withdrawal request could not be sent. Your balance has been restored. Please try again in a little while.", nil)
		return handlers.EndConversation()
	}

	_, _ = msg.Reply(b,
		fmt.Sprintf("🎉 <b>Withdrawal request submitted!</b>\n\n"+
			"💸 Amount: <b>%s</b>\n"+
			"🆔 UPI ID: <code>%s</code>\n\n"+
			"🕒 Review can take a few hours. You will get a message as soon as it is approved.",
			money(amount), html.EscapeString(userInfo.UPI)),
		&gotgbot.SendMessageOpts{
			ParseMode: "HTML",
			ReplyMarkup: gotgbot.InlineKeyboardMarkup{
				InlineKeyboard: [][]gotgbot.InlineKeyboardButton{homeRow()},
			},
		})

	return handlers.EndConversation()
}

// parseWithdrawalData reads "<prefix>.<user_id>.<amount>" from an OLD-style button.
// (New requests use the admin panel buttons; this only keeps old requests working.)
func parseWithdrawalData(data string) (int64, float64, bool) {
	parts := strings.Split(data, ".")
	if len(parts) < 3 {
		return 0, 0, false
	}

	userID, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || userID <= 0 {
		return 0, 0, false
	}

	// the amount has a dot in it (50.00), so join the remaining parts again
	amount, err := strconv.ParseFloat(strings.Join(parts[2:], "."), 64)
	if err != nil || math.IsNaN(amount) || math.IsInf(amount, 0) || amount <= 0 {
		return 0, 0, false
	}

	return userID, amount, true
}

// old owner button: confirm_withdrawal.<user_id>.<amount>
func confirmWithdrawal(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	query := ctx.CallbackQuery

	if query.From.Id != OwnerID {
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
			Text:      "❌ Only the owner can approve.",
			ShowAlert: true,
		})
		return nil
	}

	userID, amount, ok := parseWithdrawalData(query.Data)
	if !ok {
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
			Text:      "❌ Invalid callback data.",
			ShowAlert: true,
		})
		return nil
	}

	_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
		Text: "✅ Approved",
	})

	_, _, _ = msg.EditText(b, fmt.Sprintf("✅ Paid: %s sent to user %d.", money(amount), userID), nil)

	_, err := b.SendMessage(userID, fmt.Sprintf(
		"🎉 <b>Withdrawal Approved!</b>\n\n"+
			"✅ Your withdrawal request has been approved.\n"+
			"💸 Amount: <b>%s</b>\n\n"+
			"Thank you for trusting us! 🚀",
		money(amount)), &gotgbot.SendMessageOpts{
		ParseMode: "HTML",
		ReplyMarkup: gotgbot.InlineKeyboardMarkup{
			InlineKeyboard: [][]gotgbot.InlineKeyboardButton{homeRow()},
		},
	})
	if err != nil {
		_, _ = msg.Reply(b, "❌ The approval message could not be sent to the user. "+CustomError(err).Error(), nil)
	}

	return nil
}

// old owner button: reject_withdrawal.<user_id>.<amount>  (money goes back to the user)
func rejectWithdrawal(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	query := ctx.CallbackQuery

	if query.From.Id != OwnerID {
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
			Text:      "❌ Only the owner can reject.",
			ShowAlert: true,
		})
		return nil
	}

	userID, amount, ok := parseWithdrawalData(query.Data)
	if !ok {
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
			Text:      "❌ Invalid callback data.",
			ShowAlert: true,
		})
		return nil
	}

	if err := updateUserBalance(userID, amount); err != nil {
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
			Text:      "❌ Refund failed. Please try again.",
			ShowAlert: true,
		})
		log.Printf("Failed to refund user %d: %v", userID, err)
		return nil
	}

	_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
		Text: "❌ Rejected and refunded",
	})

	_, _, _ = msg.EditText(b, fmt.Sprintf("❌ Rejected: %s added back to the wallet of user %d.", money(amount), userID), nil)

	_, err := b.SendMessage(userID, fmt.Sprintf(
		"❌ <b>Withdrawal Rejected</b>\n\n"+
			"💸 <b>%s</b> has been added back to your wallet.\n\n"+
			"If you have any questions, please contact Support.",
		money(amount)), &gotgbot.SendMessageOpts{
		ParseMode: "HTML",
		ReplyMarkup: gotgbot.InlineKeyboardMarkup{
			InlineKeyboard: [][]gotgbot.InlineKeyboardButton{homeRow()},
		},
	})
	if err != nil {
		_, _ = msg.Reply(b, "❌ The message could not be sent to the user. "+CustomError(err).Error(), nil)
	}

	return nil
}
