package main

import (
	"fmt"
	"html"
	"strings"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers"
)

// conversation state used while the owner is typing a channel ID
const AddChannel = "AddChannel"

const adminText = "🛠 <b>Admin Panel</b>\n\nChoose an option below."

func adminMarkup() gotgbot.InlineKeyboardMarkup {
	return gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{{Text: "📢 Channels", CallbackData: "admch"}},
			{{Text: "📊 Stats", CallbackData: "admstats"}},
		},
	}
}

func backToPanelMarkup() gotgbot.InlineKeyboardMarkup {
	return gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{{Text: "⬅️ Back", CallbackData: "admhome"}},
		},
	}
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

// channelsView builds the text and buttons of the Channels page.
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
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{Text: "❌ Remove " + name, CallbackData: fmt.Sprintf("admrm.%d", ch.ID)},
		})
	}

	if len(envFSubIds) > 0 {
		sb.WriteString("\n<b>From .env (FSUB_IDS, cannot be removed here):</b>\n")
		for _, id := range envFSubIds {
			sb.WriteString(fmt.Sprintf("• <code>%d</code>\n", id))
		}
	}

	sb.WriteString("\nBot must be an <b>admin</b> in every channel.")

	rows = append(rows,
		[]gotgbot.InlineKeyboardButton{{Text: "➕ Add Channel", CallbackData: "admadd"}},
		[]gotgbot.InlineKeyboardButton{{Text: "⬅️ Back", CallbackData: "admhome"}},
	)

	return sb.String(), gotgbot.InlineKeyboardMarkup{InlineKeyboard: rows}
}

// registerChannel checks that the bot is admin in the channel, saves it and
// refreshes the live force-sub list.
func registerChannel(b *gotgbot.Bot, chatID int64) (*Channel, error) {
	chat, err := b.GetChat(chatID, nil)
	if err != nil {
		return nil, fmt.Errorf("Channel not found. Check the ID and make sure the bot is added to it.")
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

// /admin
func adminPanel(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	if ctx.EffectiveUser.Id != OwnerID {
		_, _ = msg.Reply(b, "❌ You are not authorized to use this command.", nil)
		return nil
	}

	_, err := msg.Reply(b, adminText, &gotgbot.SendMessageOpts{
		ParseMode:   "HTML",
		ReplyMarkup: adminMarkup(),
	})
	return err
}

// button: admhome
func adminHome(b *gotgbot.Bot, ctx *ext.Context) error {
	if denyIfNotOwner(b, ctx) {
		return nil
	}

	_, _ = ctx.CallbackQuery.Answer(b, nil)
	_, _, _ = ctx.EffectiveMessage.EditText(b, adminText, &gotgbot.EditMessageTextOpts{
		ParseMode:   "HTML",
		ReplyMarkup: adminMarkup(),
	})
	return nil
}

// button: admstats
func adminStats(b *gotgbot.Bot, ctx *ext.Context) error {
	if denyIfNotOwner(b, ctx) {
		return nil
	}

	users, _ := getAllUsers()
	text := fmt.Sprintf(
		"📊 <b>Bot Statistics</b>\n\n👥 Total Users: <b>%d</b>\n📢 Force-Sub Channels: <b>%d</b>",
		len(users), len(getFSubIDs()),
	)

	_, _ = ctx.CallbackQuery.Answer(b, nil)
	_, _, _ = ctx.EffectiveMessage.EditText(b, text, &gotgbot.EditMessageTextOpts{
		ParseMode:   "HTML",
		ReplyMarkup: backToPanelMarkup(),
	})
	return nil
}

// button: admch
func adminChannels(b *gotgbot.Bot, ctx *ext.Context) error {
	if denyIfNotOwner(b, ctx) {
		return nil
	}

	text, markup := channelsView()
	_, _ = ctx.CallbackQuery.Answer(b, nil)
	_, _, _ = ctx.EffectiveMessage.EditText(b, text, &gotgbot.EditMessageTextOpts{
		ParseMode:   "HTML",
		ReplyMarkup: markup,
	})
	return nil
}

// button: admrm.<channel_id>
func adminRemoveChannel(b *gotgbot.Bot, ctx *ext.Context) error {
	if denyIfNotOwner(b, ctx) {
		return nil
	}

	query := ctx.CallbackQuery
	parts := strings.Split(query.Data, ".")
	if len(parts) < 2 {
		_, _ = query.Answer(b, nil)
		return nil
	}

	if err := removeChannelDB(stringToInt64(parts[1])); err != nil {
		_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{
			Text:      "❌ Failed to remove the channel.",
			ShowAlert: true,
		})
		return nil
	}
	_ = reloadFSubIDs()

	_, _ = query.Answer(b, &gotgbot.AnswerCallbackQueryOpts{Text: "✅ Channel removed."})

	text, markup := channelsView()
	_, _, _ = ctx.EffectiveMessage.EditText(b, text, &gotgbot.EditMessageTextOpts{
		ParseMode:   "HTML",
		ReplyMarkup: markup,
	})
	return nil
}

// button: admadd  (starts the "send channel ID" conversation)
func adminAddStart(b *gotgbot.Bot, ctx *ext.Context) error {
	if denyIfNotOwner(b, ctx) {
		return handlers.EndConversation()
	}

	_, _ = ctx.CallbackQuery.Answer(b, nil)

	text := "➕ <b>Add Channel</b>\n\n" +
		"Send the channel ID (it looks like <code>-1001234567890</code>).\n\n" +
		"⚠️ Make the bot an <b>admin</b> in that channel first.\n" +
		"💡 To get the ID, forward any post of the channel to @RawDataBot.\n\n" +
		"To cancel, click /cancel ."

	_, _, err := ctx.EffectiveMessage.EditText(b, text, &gotgbot.EditMessageTextOpts{
		ParseMode: "HTML",
	})
	if err != nil {
		_, _ = ctx.EffectiveMessage.Reply(b, "❌ Something went wrong. Please try again.", nil)
		return handlers.EndConversation()
	}

	return handlers.NextConversationState(AddChannel)
}

// the channel ID typed by the owner
func adminAddAsk(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	if ctx.EffectiveUser.Id != OwnerID {
		return handlers.EndConversation()
	}

	ch, err := registerChannel(b, stringToInt64(msg.Text))
	if err != nil {
		// stay in the conversation so the owner can try again
		_, _ = msg.Reply(b, "❌ "+html.EscapeString(err.Error())+"\n\nSend the channel ID again, or click /cancel .", &gotgbot.SendMessageOpts{
			ParseMode: "HTML",
		})
		return nil
	}

	name := ch.Title
	if name == "" {
		name = fmt.Sprintf("%d", ch.ID)
	}

	_, _ = msg.Reply(b, fmt.Sprintf("✅ <b>%s</b> added.\nUsers must now join it to use the bot.", html.EscapeString(name)), &gotgbot.SendMessageOpts{
		ParseMode: "HTML",
		ReplyMarkup: gotgbot.InlineKeyboardMarkup{
			InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
				{{Text: "📢 Channels", CallbackData: "admch"}},
			},
		},
	})
	return handlers.EndConversation()
}

// /addchannel <channel_id>  (shortcut for the same thing)
func addChannelCmd(b *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	if ctx.EffectiveUser.Id != OwnerID {
		_, _ = msg.Reply(b, "❌ You are not authorized to use this command.", nil)
		return nil
	}

	args := ctx.Args()[1:]
	if len(args) < 1 || stringToInt64(args[0]) == 0 {
		_, _ = msg.Reply(b, "❌ Invalid arguments.\n\nUsage: <code>/addchannel &lt;channel_id&gt;</code>", &gotgbot.SendMessageOpts{
			ParseMode: "HTML",
		})
		return nil
	}

	ch, err := registerChannel(b, stringToInt64(args[0]))
	if err != nil {
		_, _ = msg.Reply(b, "❌ "+html.EscapeString(err.Error()), &gotgbot.SendMessageOpts{ParseMode: "HTML"})
		return nil
	}

	name := ch.Title
	if name == "" {
		name = fmt.Sprintf("%d", ch.ID)
	}
	_, _ = msg.Reply(b, fmt.Sprintf("✅ <b>%s</b> added.", html.EscapeString(name)), &gotgbot.SendMessageOpts{ParseMode: "HTML"})
	return nil
}
