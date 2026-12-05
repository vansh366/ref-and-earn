package main

import (
	"fmt"
	"log"
	"sync"

	"github.com/PaulSonOfLars/gotgbot/v2"
)

var (
	chatInviteLinks = make(map[int64]string)
	chatCacheMutex  sync.RWMutex
	memberStatuses  = map[string]bool{
		"member":        true,
		"administrator": true,
		"creator":       true,
	}
)

// retryMarkup builds one Join button per missing channel and a Try again button.
func retryMarkup(b *gotgbot.Bot, args string, links []string) *gotgbot.InlineKeyboardMarkup {
	var buttons [][]gotgbot.InlineKeyboardButton
	for i, link := range links {
		buttons = append(buttons, []gotgbot.InlineKeyboardButton{
			{Text: fmt.Sprintf("Jᴏɪɴ Cʜᴀɴɴᴇʟ %d", i+1), Url: link},
		})
	}

	retryURL := fmt.Sprintf("https://t.me/%s", b.Username)
	if args != "" {
		retryURL = fmt.Sprintf("https://t.me/%s?start=%s", b.Username, args)
	}
	buttons = append(buttons, []gotgbot.InlineKeyboardButton{
		{Text: "Tʀʏ ᴀɢᴀɪɴ", Url: retryURL},
	})

	return &gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: buttons,
	}
}

func fetchInviteLink(b *gotgbot.Bot, chatID int64) (string, error) {
	chatCacheMutex.RLock()
	if link, found := chatInviteLinks[chatID]; found {
		chatCacheMutex.RUnlock()
		return link, nil
	}
	chatCacheMutex.RUnlock()

	chatCacheMutex.Lock()
	defer chatCacheMutex.Unlock()

	if link, found := chatInviteLinks[chatID]; found {
		return link, nil
	}

	chat, err := b.GetChat(chatID, nil)
	if err != nil {
		log.Printf("Error getting chat: %s", err)
		return "", err
	}

	link := chat.InviteLink
	if link == "" && chat.Username != "" {
		// public channel: no invite link needed, the username link works
		link = "https://t.me/" + chat.Username
	}
	if link == "" {
		// private channel: ask Telegram for an invite link (the bot needs the
		// "Invite users via link" admin right)
		exported, expErr := b.ExportChatInviteLink(chatID, nil)
		if expErr != nil {
			log.Printf("Error exporting invite link: %s", expErr)
		} else {
			link = exported
		}
	}

	if link != "" {
		chatInviteLinks[chatID] = link
	}
	return link, nil
}

// fSub checks every force-subscribe channel. If the user has not joined some of
// them, ONE message with a Join button for each missing channel is sent.
func fSub(b *gotgbot.Bot, userId int64, arg string) (bool, error) {
	chats := getFSubIDs()
	if len(chats) == 0 {
		return true, nil
	}

	var links []string
	for _, chatID := range chats {
		userMember, err := b.GetChatMember(chatID, userId, nil)
		if err != nil {
			return false, fmt.Errorf("error getting chat member: %s", err)
		}

		mem := userMember.MergeChatMember()
		if memberStatuses[mem.Status] {
			continue
		}

		inviteLink, err := fetchInviteLink(b, chatID)
		if err != nil || inviteLink == "" {
			return false, fmt.Errorf("invite link not available")
		}
		links = append(links, inviteLink)
	}

	if len(links) == 0 {
		return true, nil
	}

	btn := retryMarkup(b, arg, links)
	_, err := b.SendMessage(userId, "❌ You must join all the channels below to use this bot.\nPlease join them and try again.", &gotgbot.SendMessageOpts{
		ReplyMarkup: btn,
	})
	if err != nil {
		log.Printf("Error sending message: %s", err)
	}

	return false, nil
}
