package main

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mdp/qrterminal/v3"
	qrcode "github.com/skip2/go-qrcode"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waCompanionReg"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"
)

// openWhatsApp loads the saved WhatsApp login (if any) from kuku-data/session.db.
func (a *App) openWhatsApp(ctx context.Context) error {
	// This is the name shown on your phone under "Linked devices".
	store.SetOSInfo("kuku", [3]uint32{1, 0, 0})
	store.DeviceProps.PlatformType = waCompanionReg.DeviceProps_DESKTOP.Enum()
	store.DeviceProps.RequireFullSync = proto.Bool(true)
	store.DeviceProps.HistorySyncConfig.FullSyncDaysLimit = proto.Uint32(365)

	path := filepath.Join(a.dataDir, "session.db")
	db, err := sql.Open("sqlite", sqliteDSN(path, "foreign_keys(1)", "busy_timeout(5000)", "journal_mode(WAL)"))
	if err != nil {
		return err
	}
	container := sqlstore.NewWithDB(db, "sqlite3", waLog.Noop)
	if err := container.Upgrade(ctx); err != nil {
		return fmt.Errorf("preparing session.db: %w", err)
	}
	device, err := container.GetFirstDevice(ctx)
	if err != nil {
		return fmt.Errorf("reading session.db: %w", err)
	}
	a.container = container
	a.cli = whatsmeow.NewClient(device, waLog.Stdout("WhatsApp", "ERROR", true))
	a.cli.AddEventHandler(a.onEvent)
	return nil
}

func (a *App) isLinked() bool { return a.cli.Store.ID != nil }

// link shows a QR code and waits until it is scanned on the phone.
func (a *App) link(ctx context.Context) error {
	qrChan, err := a.cli.GetQRChannel(ctx)
	if err != nil {
		return err
	}
	if err := a.cli.Connect(); err != nil {
		return fmt.Errorf("could not reach WhatsApp (check your internet): %w", err)
	}
	pngPath := filepath.Join(a.dataDir, "qr.png")
	defer os.Remove(pngPath)

	first := true
	for item := range qrChan {
		switch item.Event {
		case whatsmeow.QRChannelEventCode:
			if first {
				say("")
				say("STEP 1 — Link kuku to your WhatsApp")
				say("  On your phone: WhatsApp → Settings (or ⋮) → Linked devices → Link a device,")
				say("  then point the camera at this QR code:")
				first = false
			} else {
				say("")
				say("The QR code changed (they expire every ~20 seconds). Scan this new one:")
			}
			qrterminal.GenerateWithConfig(item.Code, qrterminal.Config{
				Level: qrterminal.L, Writer: os.Stdout, HalfBlocks: true,
				BlackChar: qrterminal.BLACK_BLACK, WhiteBlackChar: qrterminal.WHITE_BLACK,
				WhiteChar: qrterminal.WHITE_WHITE, BlackWhiteChar: qrterminal.BLACK_WHITE, QuietZone: 2,
			})
			if err := qrcode.WriteFile(item.Code, qrcode.Medium, 320, pngPath); err == nil {
				say("  If the camera can't read it, open this picture instead: " + pngPath)
			}
		case whatsmeow.QRChannelSuccess.Event:
			say("")
			say("✔ Linked! (It shows as \"kuku\" in Linked devices on your phone.)")
			return nil
		case whatsmeow.QRChannelTimeout.Event:
			return errors.New("the QR code was not scanned in time — start kuku again to get a new one")
		case whatsmeow.QRChannelEventError:
			return fmt.Errorf("linking failed: %v", item.Error)
		case whatsmeow.QRChannelEventPasskeyRequest:
			return errors.New("WhatsApp asked for a passkey to link this device, which kuku can't do — try again, or turn off passkey linking in WhatsApp's account settings")
		case whatsmeow.QRChannelEventPasskeyResponse:
			if item.PasskeyConfirmation != nil && !item.PasskeyConfirmation.SkipHandoffUX {
				say("Check that your phone shows this code: " + item.PasskeyConfirmation.Code)
			}
		case whatsmeow.QRChannelScannedWithoutMultidevice.Event:
			say("Your WhatsApp needs updating to use Linked devices. Update it, then scan again.")
		default:
			if strings.HasPrefix(item.Event, "err-") {
				return fmt.Errorf("linking failed (%s) — if it says 'outdated', download the newest kuku", item.Event)
			}
		}
	}
	return errors.New("linking stopped unexpectedly — start kuku again")
}

// chooseGroup lists the groups you are in and saves the one you pick.
func (a *App) chooseGroup(ctx context.Context) error {
	say("")
	say("Loading your groups…")
	if !a.cli.WaitForConnection(90 * time.Second) {
		return errors.New("could not connect to WhatsApp to load your groups — check your internet and start kuku again")
	}
	groups, err := a.cli.GetJoinedGroups(ctx)
	if err != nil {
		return fmt.Errorf("could not load your groups: %w", err)
	}
	var list []*types.GroupInfo
	for _, g := range groups {
		if g.IsParent { // community "parent" entries have no chat of their own
			continue
		}
		list = append(list, g)
	}
	if len(list) == 0 {
		return errors.New("you are not in any WhatsApp groups")
	}
	sort.Slice(list, func(i, j int) bool { return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name) })

	in := bufio.NewReader(os.Stdin)
	shown := list
	for {
		say("")
		say("STEP 2 — Choose your group")
		for i, g := range shown {
			fmt.Printf("  %3d. %s\n", i+1, g.Name)
		}
		fmt.Print("Type the group's number and press Enter (or type part of its name to filter): ")
		line, err := in.ReadString('\n')
		if err != nil && line == "" {
			return errors.New("no group was chosen")
		}
		line = strings.TrimSpace(line)
		if n, err := strconv.Atoi(line); err == nil && n >= 1 && n <= len(shown) {
			g := shown[n-1]
			a.mu.Lock()
			a.cfg.GroupJID, a.cfg.GroupName = g.JID.String(), g.Name
			pending := a.pending[g.JID]
			a.pending = map[types.JID][]*events.Message{} // forget all other chats
			a.mu.Unlock()
			if err := a.cfg.Save(); err != nil {
				return err
			}
			say("✔ Connected to group: " + g.Name)
			for _, evt := range pending {
				a.save(ctx, evt, false)
			}
			return nil
		}
		var filtered []*types.GroupInfo
		for _, g := range list {
			if line == "" || strings.Contains(strings.ToLower(g.Name), strings.ToLower(line)) {
				filtered = append(filtered, g)
			}
		}
		if len(filtered) == 0 {
			say("No group matches \"" + line + "\". Showing all groups again.")
			filtered = list
		}
		shown = filtered
	}
}

func (a *App) groupJID() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg.GroupJID
}

// ---------- events from WhatsApp ----------

func (a *App) onEvent(evt any) {
	ctx := context.Background()
	switch v := evt.(type) {
	case *events.Message:
		a.handleMessage(ctx, v, true)
	case *events.HistorySync:
		a.handleHistory(ctx, v)
	case *events.Connected:
		a.status.Set(true, false)
		logf("Connected to WhatsApp — new messages will be saved live")
	case *events.Disconnected:
		a.status.Set(false, false)
		logf("Lost connection to WhatsApp — reconnecting automatically…")
	case *events.LoggedOut:
		a.status.Set(false, true)
		logf("!! kuku was logged out of WhatsApp (unlinked on the phone, or the phone was offline for 14+ days).")
		logf("!! Close this window and run:  kuku.exe reset")
	case *events.StreamReplaced:
		a.status.Set(false, false)
		logf("!! kuku is running twice. Close the other kuku window — only one can run at a time.")
	case *events.TemporaryBan:
		logf("!! WhatsApp temporarily blocked this account: %s", v.String())
	case *events.ClientOutdated:
		logf("!! WhatsApp says this version of kuku is too old. Get the newest kuku and rebuild it.")
	}
}

func (a *App) handleMessage(ctx context.Context, evt *events.Message, live bool) {
	chat := evt.Info.Chat
	if chat.Server != types.GroupServer {
		return // never look at personal chats
	}
	a.mu.Lock()
	target := a.cfg.GroupJID
	if target == "" {
		// No group chosen yet (first start): hold group messages in memory until you pick one.
		// The cap is only a safety net for people in very many busy groups.
		if len(a.pending[chat]) < 50000 {
			a.pending[chat] = append(a.pending[chat], evt)
		}
		a.mu.Unlock()
		return
	}
	a.mu.Unlock()
	if chat.String() != target {
		return
	}
	a.save(ctx, evt, live)
}

func (a *App) handleHistory(ctx context.Context, evt *events.HistorySync) {
	target := a.groupJID()
	saved := 0
	for _, conv := range evt.Data.GetConversations() {
		chat, err := types.ParseJID(conv.GetID())
		if err != nil || chat.Server != types.GroupServer {
			continue
		}
		if target != "" && chat.String() != target {
			continue
		}
		for _, hm := range conv.GetMessages() {
			msg, err := a.cli.ParseWebMessage(chat, hm.GetMessage())
			if err != nil {
				continue
			}
			if target == "" {
				a.handleMessage(ctx, msg, false)
			} else if a.save(ctx, msg, false) {
				saved++
			}
		}
	}
	if saved > 0 {
		logf("Received %d older messages from WhatsApp's history", saved)
	}
}

// save writes one group message to messages.db. Returns true if it was new.
func (a *App) save(ctx context.Context, evt *events.Message, live bool) bool {
	m := evt.Message
	if pm := m.GetProtocolMessage(); pm != nil {
		switch pm.GetType() {
		case waE2E.ProtocolMessage_REVOKE:
			_ = a.store.Delete(pm.GetKey().GetID())
		case waE2E.ProtocolMessage_MESSAGE_EDIT:
			if _, text := describe(pm.GetEditedMessage()); text != "" {
				_ = a.store.Edit(pm.GetKey().GetID(), text)
			}
		}
		return false
	}
	kind, text := describe(m)
	if kind == "" {
		return false // reactions, poll votes, system messages, etc.
	}
	if evt.IsEdit { // edits that come through history already carry the original ID
		_ = a.store.Edit(evt.Info.ID, text)
		return false
	}
	isNew, err := a.store.Save(Msg{
		ID:         evt.Info.ID,
		Time:       evt.Info.Timestamp,
		SenderJID:  evt.Info.Sender.ToNonAD().String(),
		SenderName: a.senderName(ctx, evt.Info),
		Kind:       kind,
		Text:       text,
		ReplyTo:    replyTo(m),
	})
	if err != nil {
		logf("Could not save a message: %v", err)
		return false
	}
	if live && isNew {
		logf("New message saved")
	}
	return isNew
}

// senderName finds the best readable name: your contact name, then their WhatsApp name, then number.
func (a *App) senderName(ctx context.Context, info types.MessageInfo) string {
	if info.IsFromMe {
		return "Me"
	}
	cands := []types.JID{info.Sender.ToNonAD()}
	if !info.SenderAlt.IsEmpty() {
		cands = append(cands, info.SenderAlt.ToNonAD())
	} else if info.Sender.Server == types.HiddenUserServer {
		if pn, err := a.cli.Store.LIDs.GetPNForLID(ctx, info.Sender.ToNonAD()); err == nil && !pn.IsEmpty() {
			cands = append(cands, pn)
		}
	}
	var first, push, redacted string
	for _, j := range cands {
		c, err := a.cli.Store.Contacts.GetContact(ctx, j)
		if err != nil || !c.Found {
			continue
		}
		if c.FullName != "" {
			return c.FullName
		}
		if first == "" {
			first = c.FirstName
		}
		if push == "" {
			push = c.PushName
			if push == "" {
				push = c.BusinessName
			}
		}
		if redacted == "" {
			redacted = c.RedactedPhone
		}
	}
	switch {
	case first != "":
		return first
	case info.PushName != "" && info.PushName != "-":
		return info.PushName
	case push != "":
		return push
	}
	for _, j := range cands {
		if j.Server == types.DefaultUserServer {
			return "+" + j.User
		}
	}
	if redacted != "" {
		return redacted
	}
	return "Unknown member"
}

// describe turns a WhatsApp message into (kind, readable text). kind "" means "skip it".
func describe(m *waE2E.Message) (string, string) {
	if m == nil {
		return "", ""
	}
	switch {
	case m.GetConversation() != "":
		return "text", m.GetConversation()
	case m.GetExtendedTextMessage() != nil:
		return "text", m.GetExtendedTextMessage().GetText()
	case m.GetImageMessage() != nil:
		return "photo", m.GetImageMessage().GetCaption()
	case m.GetVideoMessage() != nil:
		return "video", m.GetVideoMessage().GetCaption()
	case m.GetPtvMessage() != nil:
		return "video note", ""
	case m.GetAudioMessage() != nil:
		if m.GetAudioMessage().GetPTT() {
			return "voice note", ""
		}
		return "audio", ""
	case m.GetDocumentMessage() != nil:
		d := m.GetDocumentMessage()
		return "file", strings.TrimSpace(d.GetFileName() + " " + d.GetCaption())
	case m.GetStickerMessage() != nil:
		return "sticker", ""
	case m.GetLocationMessage() != nil:
		l := m.GetLocationMessage()
		return "location", strings.TrimSpace(l.GetName() + " " + l.GetAddress())
	case m.GetLiveLocationMessage() != nil:
		return "live location", m.GetLiveLocationMessage().GetCaption()
	case m.GetContactMessage() != nil:
		return "contact card", m.GetContactMessage().GetDisplayName()
	case m.GetContactsArrayMessage() != nil:
		return "contact cards", m.GetContactsArrayMessage().GetDisplayName()
	case m.GetGroupInviteMessage() != nil:
		return "group invite", m.GetGroupInviteMessage().GetGroupName()
	case m.GetEventMessage() != nil:
		e := m.GetEventMessage()
		text := e.GetName()
		if e.GetStartTime() > 0 {
			text += " — starts " + time.Unix(e.GetStartTime(), 0).Format("Mon 2006-01-02 15:04")
		}
		if e.GetDescription() != "" {
			text += " — " + e.GetDescription()
		}
		return "event", text
	}
	for _, p := range []*waE2E.PollCreationMessage{m.GetPollCreationMessage(), m.GetPollCreationMessageV2(),
		m.GetPollCreationMessageV3(), m.GetPollCreationMessageV5(), m.GetPollCreationMessageV6()} {
		if p != nil {
			var opts []string
			for _, o := range p.GetOptions() {
				opts = append(opts, o.GetOptionName())
			}
			return "poll", p.GetName() + " — options: " + strings.Join(opts, " / ")
		}
	}
	return "", ""
}

func replyTo(m *waE2E.Message) string {
	type hasContext interface{ GetContextInfo() *waE2E.ContextInfo }
	for _, part := range []hasContext{m.GetExtendedTextMessage(), m.GetImageMessage(), m.GetVideoMessage(),
		m.GetAudioMessage(), m.GetDocumentMessage(), m.GetStickerMessage()} {
		if id := part.GetContextInfo().GetStanzaID(); id != "" {
			return id
		}
	}
	return ""
}
