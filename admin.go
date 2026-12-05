package main

import (
	"fmt"
	"html"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

// ---------------------------------------------------------------------------
// Admin state: when the panel asks the owner to type something (a user ID,
// an amount, a broadcast message ...) the pending action is kept here.
// ---------------------------------------------------------------------------

type adminState struct {
	Action string
	UserID int64
	MsgID  int64
}

var (
	adminMu sync.Mutex
	adminSt *adminState
)

func setAdminState(s *adminState) {
	adminMu.Lock()
	adminSt = s
	adminMu.Unlock()
}

func getAdminState() *adminState {
	adminMu.Lock()
	defer adminMu.Unlock()
	return adminSt
}

func clearAdminState() {
	setAdminState(nil)
}

// ---------------------------------------------------------------------------
// Small helpers
// ---------------------------------------------------------------------------

func ibtn(text, data string) gotgbot.InlineKeyboardButton {
	return gotgbot.InlineKeyboardButton{Text: text, CallbackData: data}
}

func irow(buttons ...gotgbot.InlineKeyboardButton) []gotgbot.InlineKeyboardButton {
	return buttons
}

func ikb(rows ...[]gotgbot.InlineKeyboardButton) gotgbot.InlineKeyboardMarkup {
	return gotgbot.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func backRow() []gotgbot.InlineKeyboardButton {
	return irow(ibtn("⬅️ Back to Panel", "adm:home"))
}

func onOff(v bool) string {
	if v {
		return "ON"
	}
	return "OFF"
}

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.In(istLoc).Format("02 Jan 15:04")
}

func mention(id int64, name string) string {
	if name == "" {
		name = strconv.FormatInt(id, 10)
	}
	return fmt.Sprintf(`<a href="tg://user?id=%d">%s</a>`, id, html.EscapeString(name))
}

// parseMoney reads an amount like "25", "25.5" or "₹25".
func parseMoney(s string, allowZero bool) (float64, bool) {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "₹"))
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 10000000 {
		return 0, false
	}
	if v == 0 && !allowZero {
		return 0, false
	}
	return math.Round(v*100) / 100, true
}

func nameOf(u *User) string {
	if u.Name != "" {
		return u.Name
	}
	return strconv.FormatInt(u.ID, 10)
}

// denyIfNotOwner answers the button press with an alert and returns true when
// the user is not the bot owner.
func denyIfNotOwner(b *gotgbot.Bot, ctx *ext.Context) bool {
	if ctx.EffectiveUser.Id == OwnerID {
		return false
	}
	if q := ctx.CallbackQuery; q != nil {
		_, _ = q.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
			Text:      "❌ You are not authorized.",
			ShowAlert: true,
		})
	}
	return true
}

// showView edits the panel message.
func showView(b *gotgbot.Bot, ctx *ext.Context, text string, markup gotgbot.InlineKeyboardMarkup) {
	_, _, err := ctx.EffectiveMessage.EditText(b, text, &gotgbot.EditMessageTextOpts{
		ParseMode:   "HTML",
		ReplyMarkup: markup,
	})
	if err != nil && !strings.Contains(err.Error(), "message is not modified") {
		log.Printf("admin: failed to edit message: %v", err)
	}
}

// showPrompt edits the panel message into a "please type something" screen.
func showPrompt(b *gotgbot.Bot, ctx *ext.Context, text string) {
	showView(b, ctx, text+"\n\nTo cancel, press Back or send /cancel.", ikb(backRow()))
}

func replyHTML(b *gotgbot.Bot, msg *gotgbot.Message, text string) {
	_, _ = msg.Reply(b, text, &gotgbot.SendMessageOpts{ParseMode: "HTML"})
}

func replyInline(b *gotgbot.Bot, msg *gotgbot.Message, text string, markup gotgbot.InlineKeyboardMarkup) {
	_, _ = msg.Reply(b, text, &gotgbot.SendMessageOpts{ParseMode: "HTML", ReplyMarkup: markup})
}

// ---------------------------------------------------------------------------
// Views (each returns the text and the buttons of one screen)
// ---------------------------------------------------------------------------

// The main panel: 18 options.
func panelView() (string, gotgbot.InlineKeyboardMarkup) {
	text := fmt.Sprintf(
		"🛠 <b>Admin Panel</b>\n\n"+
			"👥 Users: <b>%d</b>\n"+
			"⏳ Pending withdrawals: <b>%d</b>\n"+
			"🎁 Referral reward: <b>%s</b>  |  🎉 Joining bonus: <b>%s</b>\n"+
			"💸 Min withdraw: <b>%s</b>\n\n"+
			"Choose an option below.",
		countUsers(), countPendingWithdrawals(),
		money(getReward()), money(getBonus()), money(getMinWithdraw()))

	markup := ikb(
		irow(ibtn("📊 Statistics", "adm:stats"), ibtn("👤 User Details", "adm:user")),
		irow(ibtn("➕ Add Balance", "adm:add"), ibtn("➖ Remove Balance", "adm:rem")),
		irow(ibtn("⏳ Pending Withdrawals", "adm:pend"), ibtn("📜 Withdrawal History", "adm:hist")),
		irow(ibtn("📢 Channels", "adm:ch"), ibtn("📣 Broadcast", "adm:bc")),
		irow(ibtn("🏆 Top Referrers", "adm:topref"), ibtn("💰 Top Balances", "adm:topbal")),
		irow(ibtn("🆕 Recent Users", "adm:recent"), ibtn("🚫 Ban User", "adm:ban")),
		irow(ibtn("🔓 Banned / Unban", "adm:banned"), ibtn("🎁 Referral Reward", "adm:reward")),
		irow(ibtn("🎉 Joining Bonus", "adm:bonus"), ibtn("💸 Min Withdraw", "adm:minwd")),
		irow(ibtn("🔧 Maintenance: "+onOff(isMaintenance()), "adm:maint"), ibtn("💳 Withdrawals: "+onOff(withdrawalsOpen()), "adm:wdtoggle")),
	)
	return text, markup
}

func statsView() (string, gotgbot.InlineKeyboardMarkup) {
	users, err := getAllUsers()
	if err != nil {
		return "❌ Could not load users from the database.", ikb(backRow())
	}

	var totalBalance float64
	var referrals, banned, withUPI, today, week int

	now := time.Now().In(istLoc)
	startToday := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, istLoc)
	weekAgo := now.AddDate(0, 0, -7)

	for _, u := range users {
		totalBalance += u.Balance
		referrals += len(u.ReferredUsers)
		if u.Banned {
			banned++
		}
		if u.UPI != "" {
			withUPI++
		}
		if !u.JoinedAt.IsZero() {
			if !u.JoinedAt.Before(startToday) {
				today++
			}
			if u.JoinedAt.After(weekAgo) {
				week++
			}
		}
	}

	t := withdrawalTotals()

	text := fmt.Sprintf(
		"📊 <b>Bot Statistics</b>\n\n"+
			"👥 Total users: <b>%d</b>\n"+
			"🆕 Joined today: <b>%d</b>  |  last 7 days: <b>%d</b>\n"+
			"🤝 Total referrals: <b>%d</b>\n"+
			"🆔 Users with UPI set: <b>%d</b>\n"+
			"🚫 Banned users: <b>%d</b>\n"+
			"💰 Total wallet balance: <b>%s</b>\n\n"+
			"💸 <b>Withdrawals</b>\n"+
			"⏳ Pending: <b>%d</b> (%s)\n"+
			"✅ Paid: <b>%d</b> (%s)\n"+
			"❌ Rejected: <b>%d</b>\n\n"+
			"📢 Force-sub channels: <b>%d</b>\n"+
			"🔧 Maintenance: <b>%s</b>  |  💳 Withdrawals: <b>%s</b>",
		len(users), today, week, referrals, withUPI, banned, money(totalBalance),
		t.PendingCount, money(t.PendingAmount), t.PaidCount, money(t.PaidAmount), t.RejectedCount,
		len(getFSubIDs()), onOff(isMaintenance()), onOff(withdrawalsOpen()))

	return text, ikb(irow(ibtn("🔄 Refresh", "adm:stats")), backRow())
}

func userCardText(u *User) string {
	upi := "Not set"
	if u.UPI != "" {
		upi = "<code>" + html.EscapeString(u.UPI) + "</code>"
	}
	status := "✅ Active"
	if u.Banned {
		status = "🚫 Banned"
	}
	referrer := "None"
	if u.Referrer != 0 {
		referrer = fmt.Sprintf("<code>%d</code>", u.Referrer)
	}
	username := "-"
	if u.Username != "" {
		username = "@" + html.EscapeString(u.Username)
	}

	var refs []string
	for i, id := range u.ReferredUsers {
		if i >= 10 {
			break
		}
		refs = append(refs, fmt.Sprintf("<code>%d</code>", id))
	}
	refText := "None"
	if len(refs) > 0 {
		refText = strings.Join(refs, ", ")
		if len(u.ReferredUsers) > 10 {
			refText += fmt.Sprintf(" … +%d more", len(u.ReferredUsers)-10)
		}
	}

	return fmt.Sprintf(
		"👤 <b>User Details</b>\n\n"+
			"🔹 ID: <code>%d</code>\n"+
			"📛 Name: %s\n"+
			"🔗 Username: %s\n"+
			"📅 Joined: %s\n"+
			"🚦 Status: %s\n\n"+
			"💰 Balance: <b>%s</b>\n"+
			"🆔 UPI ID: %s\n\n"+
			"🤝 Referred by: %s\n"+
			"👥 Referred users: <b>%d</b>\n%s",
		u.ID, mention(u.ID, u.Name), username, fmtTime(u.JoinedAt), status,
		money(u.Balance), upi, referrer, len(u.ReferredUsers), refText)
}

func userCardMarkup(u *User) gotgbot.InlineKeyboardMarkup {
	id := strconv.FormatInt(u.ID, 10)
	banBtn := ibtn("🚫 Ban", "adm:uban:"+id)
	if u.Banned {
		banBtn = ibtn("✅ Unban", "adm:uunban:"+id)
	}
	return ikb(
		irow(ibtn("➕ Add Balance", "adm:ua:"+id), ibtn("➖ Remove Balance", "adm:ur:"+id)),
		irow(banBtn, ibtn("🔄 Refresh", "adm:uview:"+id)),
		backRow(),
	)
}

func showUserCard(b *gotgbot.Bot, ctx *ext.Context, userID int64) {
	u, err := getUser(userID)
	if err != nil {
		showView(b, ctx, fmt.Sprintf("❌ User <code>%d</code> not found.", userID), ikb(backRow()))
		return
	}
	showView(b, ctx, userCardText(u), userCardMarkup(u))
}

// pendingView lists the oldest pending withdrawals with Paid / Reject buttons.
func pendingView(note string) (string, gotgbot.InlineKeyboardMarkup) {
	list, err := listPendingWithdrawals(8)
	total := countPendingWithdrawals()

	var sb strings.Builder
	if note != "" {
		sb.WriteString(note + "\n\n")
	}
	sb.WriteString(fmt.Sprintf("⏳ <b>Pending Withdrawals</b> (%d)\n\n", total))

	var rows [][]gotgbot.InlineKeyboardButton

	if err != nil {
		sb.WriteString("❌ Could not load withdrawals.\n\n")
	} else if len(list) == 0 {
		sb.WriteString("🎉 No pending withdrawals.\n\n")
	}

	for i, w := range list {
		sb.WriteString(fmt.Sprintf(
			"<b>%d.</b> %s — <b>%s</b>\n🔹 ID: <code>%d</code>\n🆔 UPI: <code>%s</code>\n🕒 %s\n\n",
			i+1, mention(w.UserID, w.Name), money(w.Amount), w.UserID, html.EscapeString(w.UPI), fmtTime(w.CreatedAt)))
		h := w.ID.Hex()
		rows = append(rows, irow(
			ibtn(fmt.Sprintf("✅ Paid #%d", i+1), "adm:wpay:"+h+":l"),
			ibtn(fmt.Sprintf("❌ Reject #%d", i+1), "adm:wrej:"+h+":l"),
		))
	}

	if total > int64(len(list)) {
		sb.WriteString(fmt.Sprintf("Showing the oldest %d of %d.\n\n", len(list), total))
	}
	if len(list) > 0 {
		sb.WriteString("Pay the user by UPI first, then press <b>Paid</b>. <b>Reject</b> refunds the amount to the user's wallet.")
	}

	rows = append(rows, irow(ibtn("🔄 Refresh", "adm:pend")), backRow())
	return sb.String(), ikb(rows...)
}

func historyView() (string, gotgbot.InlineKeyboardMarkup) {
	list, err := listFinishedWithdrawals(10)

	var sb strings.Builder
	sb.WriteString("📜 <b>Withdrawal History</b> (last 10)\n\n")

	if err != nil {
		sb.WriteString("❌ Could not load withdrawals.\n")
	} else if len(list) == 0 {
		sb.WriteString("No completed withdrawals yet.\n")
	}

	for _, w := range list {
		icon := "✅ Paid"
		if w.Status == wdRejected {
			icon = "❌ Rejected"
		}
		sb.WriteString(fmt.Sprintf("%s — <b>%s</b>\n👤 %s (<code>%d</code>)\n🕒 %s\n\n",
			icon, money(w.Amount), mention(w.UserID, w.Name), w.UserID, fmtTime(w.UpdatedAt)))
	}

	return sb.String(), ikb(backRow())
}

func topReferrersView() (string, gotgbot.InlineKeyboardMarkup) {
	users, err := getAllUsers()
	if err != nil {
		return "❌ Could not load users.", ikb(backRow())
	}

	sort.Slice(users, func(i, j int) bool {
		return len(users[i].ReferredUsers) > len(users[j].ReferredUsers)
	})

	var sb strings.Builder
	sb.WriteString("🏆 <b>Top Referrers</b>\n\n")
	n := 0
	for i := range users {
		u := &users[i]
		if len(u.ReferredUsers) == 0 || n >= 10 {
			break
		}
		n++
		sb.WriteString(fmt.Sprintf("<b>%d.</b> %s (<code>%d</code>) — <b>%d</b> referrals — %s\n",
			n, mention(u.ID, nameOf(u)), u.ID, len(u.ReferredUsers), money(u.Balance)))
	}
	if n == 0 {
		sb.WriteString("No referrals yet.")
	}

	return sb.String(), ikb(backRow())
}

func topBalancesView() (string, gotgbot.InlineKeyboardMarkup) {
	users, err := getAllUsers()
	if err != nil {
		return "❌ Could not load users.", ikb(backRow())
	}

	sort.Slice(users, func(i, j int) bool {
		return users[i].Balance > users[j].Balance
	})

	var sb strings.Builder
	sb.WriteString("💰 <b>Top Balances</b>\n\n")
	n := 0
	for i := range users {
		u := &users[i]
		if u.Balance <= 0 || n >= 10 {
			break
		}
		n++
		sb.WriteString(fmt.Sprintf("<b>%d.</b> %s (<code>%d</code>) — <b>%s</b>\n",
			n, mention(u.ID, nameOf(u)), u.ID, money(u.Balance)))
	}
	if n == 0 {
		sb.WriteString("No user has a balance yet.")
	}

	return sb.String(), ikb(backRow())
}

func recentView() (string, gotgbot.InlineKeyboardMarkup) {
	users, err := getRecentUsers(10)
	if err != nil {
		return "❌ Could not load users.", ikb(backRow())
	}

	var sb strings.Builder
	sb.WriteString("🆕 <b>Recent Users</b> (last 10)\n\n")
	if len(users) == 0 {
		sb.WriteString("No users with a join date yet.")
	}
	for i := range users {
		u := &users[i]
		sb.WriteString(fmt.Sprintf("<b>%d.</b> %s (<code>%d</code>) — %s\n",
			i+1, mention(u.ID, nameOf(u)), u.ID, fmtTime(u.JoinedAt)))
	}

	return sb.String(), ikb(backRow())
}

func bannedView() (string, gotgbot.InlineKeyboardMarkup) {
	users, err := getBannedUsers(20)

	var sb strings.Builder
	sb.WriteString("🔓 <b>Banned Users</b>\n\n")

	var rows [][]gotgbot.InlineKeyboardButton
	if err != nil {
		sb.WriteString("❌ Could not load users.\n")
	} else if len(users) == 0 {
		sb.WriteString("No banned users.\n")
	}
	for i := range users {
		u := &users[i]
		sb.WriteString(fmt.Sprintf("<b>%d.</b> %s (<code>%d</code>)\n", i+1, mention(u.ID, nameOf(u)), u.ID))
		rows = append(rows, irow(ibtn(fmt.Sprintf("🔓 Unban %d", u.ID), fmt.Sprintf("adm:unban:%d", u.ID))))
	}

	rows = append(rows, backRow())
	return sb.String(), ikb(rows...)
}

func channelsView() (string, gotgbot.InlineKeyboardMarkup) {
	var sb strings.Builder
	sb.WriteString("📢 <b>Force-Subscribe Channels</b>\n\n")

	var rows [][]gotgbot.InlineKeyboardButton

	channels, err := getChannelsDB()
	if err != nil {
		sb.WriteString("❌ Could not load channels from the database.\n")
	} else if len(channels) == 0 {
		sb.WriteString("No channels added yet.\n")
	}

	for i, ch := range channels {
		name := ch.Title
		if name == "" {
			name = fmt.Sprintf("%d", ch.ID)
		}
		sb.WriteString(fmt.Sprintf("%d. %s (<code>%d</code>)\n", i+1, html.EscapeString(name), ch.ID))
		rows = append(rows, irow(ibtn("❌ Remove "+name, fmt.Sprintf("adm:chrm:%d", ch.ID))))
	}

	if len(envFSubIds) > 0 {
		sb.WriteString("\n<b>From .env (FSUB_IDS, cannot be removed here):</b>\n")
		for _, id := range envFSubIds {
			sb.WriteString(fmt.Sprintf("• <code>%d</code>\n", id))
		}
	}

	sb.WriteString("\nUsers must join <b>all</b> these channels to use the bot.\nThe bot must be an <b>admin</b> in every channel.")

	rows = append(rows, irow(ibtn("➕ Add Channel (select)", "adm:chadd")), backRow())
	return sb.String(), ikb(rows...)
}

// registerChannel checks that the bot is admin in the channel, saves it and
// refreshes the live force-sub list.
func registerChannel(b *gotgbot.Bot, chatID int64) (*Channel, error) {
	chat, err := b.GetChat(chatID, nil)
	if err != nil {
		return nil, fmt.Errorf("Channel not found. Make sure the bot is added to it.")
	}

	member, err := b.GetChatMember(chatID, b.User.Id, nil)
	if err != nil {
		return nil, fmt.Errorf("Could not check the bot's status in that channel.")
	}

	status := member.MergeChatMember().Status
	if status != "administrator" && status != "creator" {
		return nil, fmt.Errorf("The bot is not an admin in that channel. Make it admin first.")
	}

	ch := Channel{ID: chatID, Title: chat.Title, Username: chat.Username}
	if err := addChannelDB(ch); err != nil {
		return nil, fmt.Errorf("Database error while saving the channel.")
	}

	if err := reloadFSubIDs(); err != nil {
		return nil, fmt.Errorf("Saved, but could not refresh the channel list.")
	}

	return &ch, nil
}

// ---------------------------------------------------------------------------
// Commands
// ---------------------------------------------------------------------------

// /admin
func adminPanel(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	if ctx.EffectiveUser.Id != OwnerID {
		_, _ = msg.Reply(b, "❌ You are not authorized to use this command.", nil)
		return nil
	}

	clearAdminState()
	text, markup := panelView()
	replyInline(b, msg, text, markup)
	return nil
}

// /cancel (outside of the user conversations): cancels a pending admin action
func cancelAdminCmd(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	if ctx.EffectiveUser.Id == OwnerID && getAdminState() != nil {
		clearAdminState()
		_, _ = msg.Reply(b, "❌ Cancelled. Send /admin to open the panel.", &gotgbot.SendMessageOpts{
			ReplyMarkup: gotgbot.ReplyKeyboardRemove{RemoveKeyboard: true},
		})
		return nil
	}

	_, _ = msg.Reply(b, "Nothing to cancel.", nil)
	return nil
}

// /addchannel <channel_id>  (shortcut)
func addChannelCmd(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	if ctx.EffectiveUser.Id != OwnerID {
		_, _ = msg.Reply(b, "❌ You are not authorized to use this command.", nil)
		return nil
	}

	args := ctx.Args()[1:]
	if len(args) < 1 || stringToInt64(args[0]) == 0 {
		replyHTML(b, msg, "❌ Invalid arguments.\n\nUsage: <code>/addchannel &lt;channel_id&gt;</code>\n\nTip: open /admin → Channels → Add Channel to pick a channel directly.")
		return nil
	}

	ch, err := registerChannel(b, stringToInt64(args[0]))
	if err != nil {
		replyHTML(b, msg, "❌ "+html.EscapeString(err.Error()))
		return nil
	}

	name := ch.Title
	if name == "" {
		name = fmt.Sprintf("%d", ch.ID)
	}
	replyHTML(b, msg, fmt.Sprintf("✅ <b>%s</b> added.", html.EscapeString(name)))
	return nil
}

// ---------------------------------------------------------------------------
// Block check: banned users and maintenance mode (runs before every handler)
// ---------------------------------------------------------------------------

func blockedMessage(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	if msg.Chat.Type == "private" {
		_, _ = msg.Reply(b, blockReason(ctx.EffectiveUser.Id), nil)
	}
	return ext.EndGroups
}

func blockedCallback(b *gotgbot.Bot, ctx *ext.Context) error {
	_, _ = ctx.CallbackQuery.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
		Text:      blockReason(ctx.CallbackQuery.From.Id),
		ShowAlert: true,
	})
	return ext.EndGroups
}

// ---------------------------------------------------------------------------
// Broadcast
// ---------------------------------------------------------------------------

// runBroadcast copies one message to every user who is not banned.
func runBroadcast(b *gotgbot.Bot, fromChat, msgID int64, markup *gotgbot.InlineKeyboardMarkup) (int, int) {
	users, err := getAllUsers()
	if err != nil {
		log.Printf("broadcast: could not load users: %v", err)
		return 0, 0
	}

	opts := &gotgbot.CopyMessageOpts{}
	if markup != nil && len(markup.InlineKeyboard) > 0 {
		opts.ReplyMarkup = markup
	}

	sent, failed := 0, 0
	for _, u := range users {
		if u.Banned {
			continue
		}
		if _, err := b.CopyMessage(u.ID, fromChat, msgID, opts); err != nil {
			failed++
		} else {
			sent++
		}
		time.Sleep(40 * time.Millisecond)
	}
	return sent, failed
}

// ---------------------------------------------------------------------------
// Button handler: every admin button starts with "adm:"
// ---------------------------------------------------------------------------

func adminCallback(b *gotgbot.Bot, ctx *ext.Context) error {
	if denyIfNotOwner(b, ctx) {
		return nil
	}

	q := ctx.CallbackQuery
	_, _ = q.Answer(b, nil)

	parts := strings.Split(q.Data, ":")
	if len(parts) < 2 {
		return nil
	}
	action := parts[1]
	arg := ""
	if len(parts) > 2 {
		arg = parts[2]
	}
	argID, _ := strconv.ParseInt(arg, 10, 64)

	switch action {

	case "home":
		clearAdminState()
		text, markup := panelView()
		showView(b, ctx, text, markup)

	case "stats":
		text, markup := statsView()
		showView(b, ctx, text, markup)

	// ----- user details -----
	case "user":
		setAdminState(&adminState{Action: "lookup"})
		showPrompt(b, ctx, "👤 <b>User Details</b>\n\nSend the <b>user ID</b> of the user.")

	case "uview":
		clearAdminState()
		showUserCard(b, ctx, argID)

	// ----- add / remove balance -----
	case "add":
		setAdminState(&adminState{Action: "add"})
		showPrompt(b, ctx, "➕ <b>Add Balance</b>\n\nSend the user ID and the amount, like this:\n<code>123456789 25</code>")

	case "rem":
		setAdminState(&adminState{Action: "remove"})
		showPrompt(b, ctx, "➖ <b>Remove Balance</b>\n\nSend the user ID and the amount, like this:\n<code>123456789 25</code>")

	case "ua":
		if argID <= 0 {
			return nil
		}
		setAdminState(&adminState{Action: "add", UserID: argID})
		showPrompt(b, ctx, fmt.Sprintf("➕ <b>Add Balance</b>\n\nUser: <code>%d</code>\nSend the amount to add.", argID))

	case "ur":
		if argID <= 0 {
			return nil
		}
		setAdminState(&adminState{Action: "remove", UserID: argID})
		showPrompt(b, ctx, fmt.Sprintf("➖ <b>Remove Balance</b>\n\nUser: <code>%d</code>\nSend the amount to remove.", argID))

	// ----- ban / unban -----
	case "ban":
		setAdminState(&adminState{Action: "ban"})
		showPrompt(b, ctx, "🚫 <b>Ban User</b>\n\nSend the <b>user ID</b> to ban.\nA banned user cannot use the bot.")

	case "uban":
		if argID == OwnerID {
			return nil
		}
		if err := setBanned(argID, true); err != nil {
			showView(b, ctx, "❌ "+html.EscapeString(err.Error()), ikb(backRow()))
			return nil
		}
		showUserCard(b, ctx, argID)

	case "uunban":
		if err := setBanned(argID, false); err != nil {
			showView(b, ctx, "❌ "+html.EscapeString(err.Error()), ikb(backRow()))
			return nil
		}
		showUserCard(b, ctx, argID)

	case "banned":
		text, markup := bannedView()
		showView(b, ctx, text, markup)

	case "unban":
		_ = setBanned(argID, false)
		text, markup := bannedView()
		showView(b, ctx, text, markup)

	// ----- withdrawals -----
	case "pend":
		text, markup := pendingView("")
		showView(b, ctx, text, markup)

	case "hist":
		text, markup := historyView()
		showView(b, ctx, text, markup)

	case "wpay", "wrej":
		oid, err := primitive.ObjectIDFromHex(arg)
		if err != nil {
			return nil
		}
		approve := action == "wpay"
		fromList := len(parts) > 3 && parts[3] == "l"

		w, perr := processWithdrawal(b, oid, approve)

		var result string
		switch {
		case perr == errAlreadyProcessed:
			result = "⚠️ This request was already processed."
		case perr != nil:
			result = "❌ " + html.EscapeString(perr.Error())
		case approve:
			result = fmt.Sprintf("✅ <b>Paid:</b> %s marked as paid to %s.", money(w.Amount), mention(w.UserID, w.Name))
		default:
			result = fmt.Sprintf("❌ <b>Rejected:</b> %s refunded to %s.", money(w.Amount), mention(w.UserID, w.Name))
		}

		if fromList {
			text, markup := pendingView(result)
			showView(b, ctx, text, markup)
		} else {
			showView(b, ctx, result, ikb(irow(ibtn("⏳ Pending Withdrawals", "adm:pend")), backRow()))
		}

	// ----- channels -----
	case "ch":
		clearAdminState()
		text, markup := channelsView()
		showView(b, ctx, text, markup)

	case "chadd":
		setAdminState(&adminState{Action: "chadd"})
		_, err := b.SendMessage(OwnerID,
			"➕ <b>Add Channel</b>\n\n"+
				"Tap <b>📢 Select Channel</b> below and pick the channel from your list.\n\n"+
				"⚠️ The bot must already be an <b>admin</b> in that channel.\n"+
				"You can also type the channel ID manually.",
			&gotgbot.SendMessageOpts{
				ParseMode: "HTML",
				ReplyMarkup: gotgbot.ReplyKeyboardMarkup{
					Keyboard: [][]gotgbot.KeyboardButton{
						{
							{
								Text: "📢 Select Channel",
								RequestChat: &gotgbot.KeyboardButtonRequestChat{
									RequestId:     1,
									ChatIsChannel: true,
									BotIsMember:   true,
								},
							},
						},
						{
							{Text: "❌ Cancel"},
						},
					},
					ResizeKeyboard:  true,
					OneTimeKeyboard: true,
				},
			})
		if err != nil {
			log.Printf("admin: could not send channel picker: %v", err)
		}

	case "chrm":
		if err := removeChannelDB(argID); err != nil {
			showView(b, ctx, "❌ Failed to remove the channel.", ikb(backRow()))
			return nil
		}
		_ = reloadFSubIDs()
		text, markup := channelsView()
		showView(b, ctx, text, markup)

	// ----- broadcast -----
	case "bc":
		setAdminState(&adminState{Action: "bc"})
		showPrompt(b, ctx, "📣 <b>Broadcast</b>\n\nSend the message you want to broadcast (text, photo, video, anything).\nYou will be asked to confirm before it is sent.")

	case "bcgo":
		st := getAdminState()
		if st == nil || st.Action != "bc_confirm" {
			showView(b, ctx, "⚠️ Nothing to broadcast. Start again from the panel.", ikb(backRow()))
			return nil
		}
		msgID := st.MsgID
		clearAdminState()
		showView(b, ctx, "📣 Broadcast started. You will get a report when it is finished.", ikb(backRow()))

		go func() {
			sent, failed := runBroadcast(b, OwnerID, msgID, nil)
			_, _ = b.SendMessage(OwnerID,
				fmt.Sprintf("✅ <b>Broadcast finished</b>\n\n📬 Delivered: <b>%d</b>\n⚠️ Failed: <b>%d</b>", sent, failed),
				&gotgbot.SendMessageOpts{ParseMode: "HTML"})
		}()

	// ----- lists -----
	case "topref":
		text, markup := topReferrersView()
		showView(b, ctx, text, markup)

	case "topbal":
		text, markup := topBalancesView()
		showView(b, ctx, text, markup)

	case "recent":
		text, markup := recentView()
		showView(b, ctx, text, markup)

	// ----- settings -----
	case "reward":
		setAdminState(&adminState{Action: "set_reward"})
		showPrompt(b, ctx, fmt.Sprintf("🎁 <b>Referral Reward</b>\n\nCurrent: <b>%s</b> per referral.\nSend the new amount in rupees.", money(getReward())))

	case "bonus":
		setAdminState(&adminState{Action: "set_bonus"})
		showPrompt(b, ctx, fmt.Sprintf("🎉 <b>Joining Bonus</b>\n\nCurrent: <b>%s</b> for every new user.\nSend the new amount in rupees (0 = no bonus).", money(getBonus())))

	case "minwd":
		setAdminState(&adminState{Action: "set_min"})
		showPrompt(b, ctx, fmt.Sprintf("💸 <b>Minimum Withdrawal</b>\n\nCurrent: <b>%s</b>.\nSend the new amount in rupees.", money(getMinWithdraw())))

	case "maint":
		if err := setMaintenance(!isMaintenance()); err != nil {
			log.Printf("admin: could not save maintenance mode: %v", err)
		}
		text, markup := panelView()
		showView(b, ctx, text, markup)

	case "wdtoggle":
		if err := setWithdrawalsOpen(!withdrawalsOpen()); err != nil {
			log.Printf("admin: could not save withdrawals switch: %v", err)
		}
		text, markup := panelView()
		showView(b, ctx, text, markup)
	}

	return nil
}

// ---------------------------------------------------------------------------
// Messages typed by the owner while an admin action is waiting
// ---------------------------------------------------------------------------

func adminInputFilter(msg *gotgbot.Message) bool {
	if msg.From == nil || msg.From.Id != OwnerID || msg.Chat.Type != "private" {
		return false
	}
	if getAdminState() == nil {
		return false
	}
	if msg.ChatShared != nil {
		return false
	}
	if strings.HasPrefix(msg.Text, "/") {
		return false
	}
	return true
}

func chatSharedFilter(msg *gotgbot.Message) bool {
	return msg.ChatShared != nil
}

// finishAddChannel saves the chosen channel and answers the owner.
func finishAddChannel(b *gotgbot.Bot, msg *gotgbot.Message, chatID int64) {
	ch, err := registerChannel(b, chatID)
	if err != nil {
		// stay in the "add channel" state so the owner can try again
		_, _ = msg.Reply(b, "❌ "+err.Error()+"\n\nPick another channel, or tap ❌ Cancel.", nil)
		return
	}
	clearAdminState()

	name := ch.Title
	if name == "" {
		name = fmt.Sprintf("%d", ch.ID)
	}
	_, _ = msg.Reply(b,
		fmt.Sprintf("✅ <b>%s</b> added.\nUsers must now join it to use the bot.", html.EscapeString(name)),
		&gotgbot.SendMessageOpts{
			ParseMode:   "HTML",
			ReplyMarkup: gotgbot.ReplyKeyboardRemove{RemoveKeyboard: true},
		})

	text, markup := channelsView()
	replyInline(b, msg, text, markup)
}

// the channel the owner picked with the "Select Channel" button
func onChatShared(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	if msg.From == nil || msg.From.Id != OwnerID {
		return nil
	}
	st := getAdminState()
	if st == nil || st.Action != "chadd" {
		return nil
	}

	finishAddChannel(b, msg, msg.ChatShared.ChatId)
	return nil
}

func adminInput(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	st := getAdminState()
	if st == nil {
		return nil
	}
	text := strings.TrimSpace(msg.Text)

	if text == "❌ Cancel" {
		clearAdminState()
		_, _ = msg.Reply(b, "❌ Cancelled. Send /admin to open the panel.", &gotgbot.SendMessageOpts{
			ReplyMarkup: gotgbot.ReplyKeyboardRemove{RemoveKeyboard: true},
		})
		return nil
	}

	// broadcast: the owner sends the message (any type), then confirms
	if st.Action == "bc" || st.Action == "bc_confirm" {
		setAdminState(&adminState{Action: "bc_confirm", MsgID: msg.MessageId})
		replyInline(b, msg,
			fmt.Sprintf("📣 Send this message to about <b>%d</b> users?", countUsers()),
			ikb(irow(ibtn("✅ Send to all", "adm:bcgo"), ibtn("❌ Cancel", "adm:home"))))
		return nil
	}

	if text == "" {
		_, _ = msg.Reply(b, "Please send a text message, or /cancel.", nil)
		return nil
	}

	switch st.Action {

	case "lookup":
		id, err := strconv.ParseInt(text, 10, 64)
		if err != nil || id <= 0 {
			_, _ = msg.Reply(b, "❌ Send a valid numeric user ID, or /cancel.", nil)
			return nil
		}
		u, err := getUser(id)
		if err != nil {
			_, _ = msg.Reply(b, "❌ User not found. Send another user ID, or /cancel.", nil)
			return nil
		}
		clearAdminState()
		replyInline(b, msg, userCardText(u), userCardMarkup(u))

	case "add", "remove":
		userID := st.UserID
		amountText := text
		if userID == 0 {
			fields := strings.Fields(text)
			if len(fields) != 2 {
				replyHTML(b, msg, "❌ Send the user ID and the amount, like this:\n<code>123456789 25</code>\n\nOr /cancel.")
				return nil
			}
			id, err := strconv.ParseInt(fields[0], 10, 64)
			if err != nil || id <= 0 {
				_, _ = msg.Reply(b, "❌ The user ID must be a number. Try again, or /cancel.", nil)
				return nil
			}
			userID = id
			amountText = fields[1]
		}

		amount, ok := parseMoney(amountText, false)
		if !ok {
			_, _ = msg.Reply(b, "❌ Send a valid amount greater than 0. Try again, or /cancel.", nil)
			return nil
		}

		if _, err := getUser(userID); err != nil {
			_, _ = msg.Reply(b, "❌ User not found. Try again, or /cancel.", nil)
			return nil
		}

		var err error
		if st.Action == "add" {
			err = updateUserBalance(userID, amount)
		} else {
			_, err = removeBalance(userID, amount)
		}
		if err != nil {
			_, _ = msg.Reply(b, "❌ Failed: "+err.Error()+"\n\nTry again, or /cancel.", nil)
			return nil
		}
		clearAdminState()

		newBalance := 0.0
		if updated, gerr := getUser(userID); gerr == nil {
			newBalance = updated.Balance
		}

		verb := "Added"
		userNote := fmt.Sprintf("💰 <b>%s</b> has been added to your wallet.\n\n💵 New balance: <b>%s</b>", money(amount), money(newBalance))
		if st.Action == "remove" {
			verb = "Removed"
			userNote = fmt.Sprintf("ℹ️ <b>%s</b> has been deducted from your wallet.\n\n💵 New balance: <b>%s</b>", money(amount), money(newBalance))
		}
		_, _ = b.SendMessage(userID, userNote, &gotgbot.SendMessageOpts{ParseMode: "HTML"})

		replyInline(b, msg,
			fmt.Sprintf("✅ <b>%s %s</b> for user <code>%d</code>.\n\n💵 New balance: <b>%s</b>", verb, money(amount), userID, money(newBalance)),
			ikb(irow(ibtn("👤 User Details", fmt.Sprintf("adm:uview:%d", userID))), backRow()))

	case "ban":
		id, err := strconv.ParseInt(text, 10, 64)
		if err != nil || id <= 0 {
			_, _ = msg.Reply(b, "❌ Send a valid numeric user ID, or /cancel.", nil)
			return nil
		}
		if id == OwnerID {
			_, _ = msg.Reply(b, "❌ You cannot ban the owner.", nil)
			return nil
		}
		if err := setBanned(id, true); err != nil {
			_, _ = msg.Reply(b, "❌ "+err.Error()+"\n\nSend another user ID, or /cancel.", nil)
			return nil
		}
		clearAdminState()
		replyInline(b, msg,
			fmt.Sprintf("🚫 User <code>%d</code> has been banned.", id),
			ikb(irow(ibtn("👤 User Details", fmt.Sprintf("adm:uview:%d", id))), backRow()))

	case "set_reward", "set_bonus", "set_min":
		v, ok := parseMoney(text, st.Action == "set_bonus")
		if !ok {
			_, _ = msg.Reply(b, "❌ Send a valid amount in rupees, like 10 or 12.5. Try again, or /cancel.", nil)
			return nil
		}

		var err error
		label := ""
		switch st.Action {
		case "set_reward":
			err = setReward(v)
			label = "Referral reward"
		case "set_bonus":
			err = setBonus(v)
			label = "Joining bonus"
		default:
			err = setMinWithdraw(v)
			label = "Minimum withdrawal"
		}
		if err != nil {
			_, _ = msg.Reply(b, "❌ Could not save the setting: "+err.Error(), nil)
			return nil
		}
		clearAdminState()
		replyInline(b, msg, fmt.Sprintf("✅ %s is now <b>%s</b>.", label, money(v)), ikb(backRow()))

	case "chadd":
		id, err := strconv.ParseInt(text, 10, 64)
		if err != nil || id == 0 {
			_, _ = msg.Reply(b, "❌ Send a valid channel ID (like -1001234567890), pick a channel with the button, or tap ❌ Cancel.", nil)
			return nil
		}
		finishAddChannel(b, msg, id)
	}

	return nil
}
