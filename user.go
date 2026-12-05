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
	ist := time.FixedZone("IST", 5*3600+1800)
	hour := time.Now().In(ist).Hour()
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
	text := fmt.Sprintf("🎁 Is bot se paise kamao! Mere link se join karo aur %s joining bonus pao 👇", money(JoiningBonus))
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
			"Wapas aapka swagat hai.\n\n"+
			"💰 <b>Balance:</b> %s\n"+
			"🤝 <b>Referred Users:</b> %d\n\n"+
			"🚀 Har refer par <b>%s</b> kamao.\n"+
			"💸 Minimum withdrawal: <b>%s</b>",
		greeting(), html.EscapeString(name), money(u.Balance), len(u.ReferredUsers), money(ReferralReward), money(MinWithdraw))
}

func welcomeNew(name string) string {
	bonusLine := ""
	if JoiningBonus > 0 {
		bonusLine = fmt.Sprintf("🎁 <b>Joining Bonus %s</b> aapke wallet mein add ho gaya hai!\n\n", money(JoiningBonus))
	}

	return fmt.Sprintf(
		"🎉 %s, <b>%s</b>!\n"+
			"<b>Refer & Earn Bot</b> mein aapka swagat hai! 🙏\n\n"+
			"%s"+
			"💰 <b>Balance:</b> %s\n"+
			"🤝 <b>Referred Users:</b> 0\n\n"+
			"🔗 Apna link dosto ko bhejo aur har refer par <b>%s</b> kamao.\n"+
			"💸 Minimum withdrawal: <b>%s</b> (UPI se)",
		greeting(), html.EscapeString(name), bonusLine, money(JoiningBonus), money(ReferralReward), money(MinWithdraw))
}

func infoText(u *User) string {
	upi := "Set nahi hai"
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
		_, _ = msg.Reply(b, "❌ Kuch gadbad ho gayi. Thodi der baad dobara try karo.", nil)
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
		_, _ = msg.Reply(b, "❌ Kuch gadbad ho gayi. Thodi der baad /start dobara dabao.", nil)
		return nil
	}

	if existingUser != nil {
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

	if referrerID != 0 {
		err = referUser(referrerID, user.Id)
		if err != nil {
			log.Printf("Failed to refer user: %v", err)
			_, _ = msg.Reply(b, "⚠️ Referral register nahi ho paaya. Dobara /start dabao.", nil)
			return nil
		}

		_, _ = b.SendMessage(referrerID, fmt.Sprintf(
			"🎉 <b>Badhai ho! Referral Successful!</b>\n\n"+
				"👤 <b>%s</b> aapke link se join hua.\n"+
				"💵 <b>%s</b> aapke wallet mein add ho gaye! 🚀\n\n"+
				"Aise hi dosto ko refer karte raho.",
			html.EscapeString(user.FirstName), money(ReferralReward)), &gotgbot.SendMessageOpts{
			ParseMode: "HTML",
		})

		err = updateUserBalance(referrerID, ReferralReward)
		if err != nil {
			log.Printf("Failed to update referrer's balance: %v", err)
		}
	} else {
		err = addUser(User{
			ID:      user.Id,
			Balance: JoiningBonus,
		})
		if err != nil {
			log.Printf("Failed to add user: %v", err)
			_, _ = msg.Reply(b, "❌ Register nahi ho paaya. Thodi der baad /start dobara dabao.", nil)
			return nil
		}
	}

	_, _ = msg.Reply(b, welcomeNew(user.FirstName), opts)
	return nil
}

// /help
func help(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage

	text := "<b>🤖 Bot Commands</b>\n\n" +
		"/start - 🚀 Bot shuru karo\n" +
		"/help - 📖 Ye help message\n" +
		"/info - ℹ️ Apni information dekho\n" +
		"/upi - 🆔 UPI ID set ya change karo\n\n" +
		"💡 <b>Kaise kamaye?</b>\n" +
		fmt.Sprintf("1️⃣ <b>Copy Link</b> dabao aur apna link dosto ko bhejo\n"+
			"2️⃣ Har dost ke join karne par aapko <b>%s</b> milenge\n"+
			"3️⃣ Dost ko bhi <b>%s</b> joining bonus milta hai\n"+
			"4️⃣ Balance <b>%s</b> hone par UPI se withdraw karo\n", money(ReferralReward), money(JoiningBonus), money(MinWithdraw))

	if ctx.EffectiveUser.Id == OwnerID {
		text += "\n<b>🔸 Owner Commands</b>\n" +
			"/admin - 🛠 Admin panel (channels add ya remove)\n" +
			"/addchannel - ➕ Channel ID se add karo\n" +
			"/add - ➕ Balance add karo\n" +
			"/remove - ➖ Balance kam karo\n" +
			"/stats - 📊 Bot statistics\n" +
			"/broadcast - 📢 Sabko message bhejo\n" +
			"/info &lt;user_id&gt; - 🔎 Kisi user ki info\n"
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
		_, _ = msg.Reply(b, "❌ User nahi mila. Pehle /start dabao.", nil)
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
			Text:      "❌ User nahi mila. Pehle /start dabao.",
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
			Text:      "❌ User nahi mila. Pehle /start dabao.",
			ShowAlert: true,
		})
		return nil
	}

	upiText := "Set nahi hai ❌"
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
		money(userInfo.Balance), len(userInfo.ReferredUsers), upiText, money(MinWithdraw))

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
			Text:      "❌ Pehle /start dabao.",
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
		Text: "Link neeche bhej diya hai 👇",
	})

	text := fmt.Sprintf(
		"🔗 <b>Aapka Referral Link</b>\n\n"+
			"<code>%s</code>\n\n"+
			"👆 Link par tap karo, copy ho jaayega. Phir dosto ko bhejo.\n\n"+
			"💰 Har dost ke join karne par aapko <b>%s</b> milenge.\n"+
			"🎁 Dost ko bhi <b>%s</b> joining bonus milega.",
		referLink(b, user.Id), money(ReferralReward), money(JoiningBonus))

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
			Text:      "❌ User nahi mila. Pehle /start dabao.",
			ShowAlert: true,
		})
		return handlers.EndConversation()
	}

	_, _ = query.Answer(b, nil)

	_, _, err := msg.EditText(b,
		"🆔 <b>UPI ID set karo</b>\n\n"+
			"Apni UPI ID bhejo, jaise <code>name@okaxis</code> ya <code>9876543210@ybl</code>.\n\n"+
			"⚠️ Dhyan se likhna, payment isi UPI ID par aayega.\n"+
			"Cancel karne ke liye /cancel dabao.",
		&gotgbot.EditMessageTextOpts{ParseMode: "HTML"})
	if err != nil {
		log.Printf("Error while editing message: %v", err)
		_, _ = msg.Reply(b, "❌ Kuch gadbad ho gayi. Dobara try karo.", nil)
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
			"❌ UPI ID sahi nahi lag rahi.\n\n"+
				"Sahi format: <code>name@bank</code> (jaise <code>rahul@okaxis</code>).\n"+
				"Dobara bhejo ya /cancel dabao.",
			&gotgbot.SendMessageOpts{ParseMode: "HTML"})
		return nil
	}

	if err := updateUserUPI(user.Id, upi); err != nil {
		log.Printf("Error while setting UPI for user %d: %v", user.Id, err)
		_, _ = msg.Reply(b, "❌ Kuch gadbad ho gayi. Dobara try karo.", nil)
		return handlers.EndConversation()
	}

	_, _ = msg.Reply(b,
		fmt.Sprintf("✅ <b>UPI ID save ho gayi!</b>\n\n🆔 <code>%s</code>\n\nAb aap withdraw kar sakte ho.", html.EscapeString(upi)),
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
		_, _ = msg.Reply(b, "❌ Pehle /start dabao.", nil)
		return nil
	}

	if len(args) < 1 {
		current := "Set nahi hai"
		if userInfo.UPI != "" {
			current = fmt.Sprintf("<code>%s</code>", html.EscapeString(userInfo.UPI))
		}
		_, _ = msg.Reply(b,
			"🆔 <b>Aapki UPI ID:</b> "+current+"\n\n"+
				"Set ya change karne ke liye likho:\n<code>/upi name@bank</code>",
			&gotgbot.SendMessageOpts{ParseMode: "HTML"})
		return nil
	}

	upi := strings.ToLower(strings.TrimSpace(args[0]))
	if !upiRegex.MatchString(upi) {
		_, _ = msg.Reply(b,
			"❌ UPI ID sahi nahi lag rahi.\n\nSahi format: <code>/upi name@bank</code>",
			&gotgbot.SendMessageOpts{ParseMode: "HTML"})
		return nil
	}

	if err = updateUserUPI(user.Id, upi); err != nil {
		log.Printf("Error while setting UPI for user %d: %v", user.Id, err)
		_, _ = msg.Reply(b, "❌ Kuch gadbad ho gayi. Dobara try karo.", nil)
		return nil
	}

	_, _ = msg.Reply(b,
		fmt.Sprintf("✅ <b>UPI ID save ho gayi!</b>\n\n🆔 <code>%s</code>", html.EscapeString(upi)),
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
			Text:      "❌ User nahi mila. Pehle /start dabao.",
			ShowAlert: true,
		})
		return nil
	}

	if userInfo.UPI == "" {
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
			Text:      "❌ Pehle apni UPI ID set karo.",
			ShowAlert: true,
		})
		_, _, _ = msg.EditText(b,
			"🆔 <b>Pehle apni UPI ID set karo</b>\n\nWithdraw ke liye UPI ID zaroori hai.",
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

	if userInfo.Balance < MinWithdraw {
		referrals := int(math.Ceil((MinWithdraw - userInfo.Balance) / ReferralReward))
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
			Text:      fmt.Sprintf("❌ Minimum withdrawal %s hai.", money(MinWithdraw)),
			ShowAlert: true,
		})
		_, _, _ = msg.EditText(b,
			fmt.Sprintf("❌ <b>Abhi withdraw nahi kar sakte</b>\n\n"+
				"💰 Aapka balance: <b>%s</b>\n"+
				"💸 Minimum withdrawal: <b>%s</b>\n\n"+
				"🤝 Bas <b>%d</b> aur refer karo aur withdraw unlock karo! 🚀",
				money(userInfo.Balance), money(MinWithdraw), referrals),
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
			"Kitna amount withdraw karna hai? Number mein bhejo.\n"+
			"Minimum <b>%s</b>, maximum <b>%s</b>.\n\n"+
			"Cancel karne ke liye /cancel dabao.",
			money(userInfo.Balance), html.EscapeString(userInfo.UPI), money(MinWithdraw), money(userInfo.Balance)),
		&gotgbot.EditMessageTextOpts{ParseMode: "HTML"})
	if err != nil {
		log.Printf("Error while editing message: %v", err)
		_, _ = msg.Reply(b, "❌ Kuch gadbad ho gayi. Dobara try karo.", nil)
		return handlers.EndConversation()
	}

	return handlers.NextConversationState(WITHDRAWAL)
}

// the withdrawal amount typed by the user
func withdrawalAsk(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	user := ctx.EffectiveUser

	text := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(msg.GetText()), "₹"))
	amount, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(amount) || math.IsInf(amount, 0) {
		_, _ = msg.Reply(b, "❌ Amount number mein bhejo, jaise 50 ya 75.5\nCancel karne ke liye /cancel dabao.", nil)
		return handlers.NextConversationState(WITHDRAWAL)
	}
	amount = math.Round(amount*100) / 100

	userInfo, err := getUser(user.Id)
	if err != nil {
		_, _ = msg.Reply(b, "❌ User nahi mila. Pehle /start dabao.", nil)
		return handlers.EndConversation()
	}

	if userInfo.UPI == "" {
		_, _ = msg.Reply(b, "❌ Pehle apni UPI ID set karo: /upi name@bank", nil)
		return handlers.EndConversation()
	}

	if amount < MinWithdraw {
		_, _ = msg.Reply(b, fmt.Sprintf("❌ Minimum withdrawal %s hai. Bada amount bhejo ya /cancel dabao.", money(MinWithdraw)), nil)
		return handlers.NextConversationState(WITHDRAWAL)
	}

	if amount > userInfo.Balance {
		_, _ = msg.Reply(b, fmt.Sprintf("❌ Balance kam hai. Aapka balance %s hai. Chhota amount bhejo ya /cancel dabao.", money(userInfo.Balance)), nil)
		return handlers.NextConversationState(WITHDRAWAL)
	}

	_, err = removeBalance(user.Id, amount)
	if err != nil {
		_, _ = msg.Reply(b, "❌ Withdrawal request nahi ho paayi. Thodi der baad dobara try karo.", nil)
		log.Printf("Failed to remove balance for user %d: %v", user.Id, err)
		return handlers.EndConversation()
	}

	buttons := gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{
				{Text: "✅ Mark as Paid", CallbackData: fmt.Sprintf("confirm_withdrawal.%d.%.2f", user.Id, amount)},
			},
			{
				{Text: "❌ Reject & Refund", CallbackData: fmt.Sprintf("reject_withdrawal.%d.%.2f", user.Id, amount)},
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
			"Pehle UPI se payment karo, phir <b>Mark as Paid</b> dabao.",
		html.EscapeString(user.FirstName), username, user.Id, money(amount), html.EscapeString(userInfo.UPI))

	_, err = b.SendMessage(LoggerID, loggerMsg, &gotgbot.SendMessageOpts{ReplyMarkup: buttons, ParseMode: "HTML"})
	if err != nil {
		// the request never reached the owner, so give the money back
		if refundErr := updateUserBalance(user.Id, amount); refundErr != nil {
			log.Printf("Failed to refund user %d: %v", user.Id, refundErr)
		}
		log.Printf("Failed to send withdrawal request to logger: %v", CustomError(err))
		_, _ = msg.Reply(b, "❌ Withdrawal request bhej nahi paaye. Aapka balance wapas add kar diya gaya hai. Thodi der baad dobara try karo.", nil)
		return handlers.EndConversation()
	}

	_, _ = msg.Reply(b,
		fmt.Sprintf("🎉 <b>Withdrawal request submit ho gayi!</b>\n\n"+
			"💸 Amount: <b>%s</b>\n"+
			"🆔 UPI ID: <code>%s</code>\n\n"+
			"🕒 Review mein kuch ghante lag sakte hain. Approve hote hi aapko message aa jaayega.",
			money(amount), html.EscapeString(userInfo.UPI)),
		&gotgbot.SendMessageOpts{
			ParseMode: "HTML",
			ReplyMarkup: gotgbot.InlineKeyboardMarkup{
				InlineKeyboard: [][]gotgbot.InlineKeyboardButton{homeRow()},
			},
		})

	return handlers.EndConversation()
}

// parseWithdrawalData reads "<prefix>.<user_id>.<amount>" from a button.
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

// owner button: confirm_withdrawal.<user_id>.<amount>
func confirmWithdrawal(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	query := ctx.CallbackQuery

	if query.From.Id != OwnerID {
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
			Text:      "❌ Sirf owner approve kar sakta hai.",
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

	_, _, _ = msg.EditText(b, fmt.Sprintf("✅ Paid: %s user %d ko bhej diye gaye.", money(amount), userID), nil)

	_, err := b.SendMessage(userID, fmt.Sprintf(
		"🎉 <b>Withdrawal Approved!</b>\n\n"+
			"✅ Aapki withdrawal request approve ho gayi hai.\n"+
			"💸 Amount: <b>%s</b>\n\n"+
			"Humpe bharosa karne ke liye shukriya! 🚀",
		money(amount)), &gotgbot.SendMessageOpts{
		ParseMode: "HTML",
		ReplyMarkup: gotgbot.InlineKeyboardMarkup{
			InlineKeyboard: [][]gotgbot.InlineKeyboardButton{homeRow()},
		},
	})
	if err != nil {
		_, _ = msg.Reply(b, "❌ User ko approval message nahi ja paaya. "+CustomError(err).Error(), nil)
	}

	return nil
}

// owner button: reject_withdrawal.<user_id>.<amount>  (money goes back to the user)
func rejectWithdrawal(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	query := ctx.CallbackQuery

	if query.From.Id != OwnerID {
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
			Text:      "❌ Sirf owner reject kar sakta hai.",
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
			Text:      "❌ Refund nahi ho paaya. Dobara try karo.",
			ShowAlert: true,
		})
		log.Printf("Failed to refund user %d: %v", userID, err)
		return nil
	}

	_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
		Text: "❌ Rejected, refund ho gaya",
	})

	_, _, _ = msg.EditText(b, fmt.Sprintf("❌ Rejected: %s user %d ke wallet mein wapas add kar diye gaye.", money(amount), userID), nil)

	_, err := b.SendMessage(userID, fmt.Sprintf(
		"❌ <b>Withdrawal Reject ho gayi</b>\n\n"+
			"💸 <b>%s</b> aapke wallet mein wapas add kar diye gaye hain.\n\n"+
			"Koi dikkat ho to Support se baat karo.",
		money(amount)), &gotgbot.SendMessageOpts{
		ParseMode: "HTML",
		ReplyMarkup: gotgbot.InlineKeyboardMarkup{
			InlineKeyboard: [][]gotgbot.InlineKeyboardButton{homeRow()},
		},
	})
	if err != nil {
		_, _ = msg.Reply(b, "❌ User ko message nahi ja paaya. "+CustomError(err).Error(), nil)
	}

	return nil
}
