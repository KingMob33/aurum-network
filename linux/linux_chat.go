package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	engine "aurum.local/chat-p2p"
	"golang.org/x/crypto/hkdf"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

type linuxChatMessage struct {
	Direction string `json:"direction"`
	Text      string `json:"text"`
	Time      string `json:"time"`
}

type linuxQueuedMessage struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	Status string `json:"status"`
	Time   string `json:"time"`
}

type linuxChatContact struct {
	Alias         string               `json:"alias"`
	Wallet        string               `json:"wallet"`
	PeerID        string               `json:"peer_id"`
	Connected     bool                 `json:"connected"`
	Expired       bool                 `json:"expired"`
	Status        string               `json:"status"`
	DeviceChanged bool                 `json:"device_change_detected"`
	HistoryError  bool                 `json:"history_error"`
	OutboxError   bool                 `json:"outbox_error"`
	Messages      []linuxChatMessage   `json:"messages"`
	Outbox        []linuxQueuedMessage `json:"outbox"`
}

type linuxChatState struct {
	Wallet         string             `json:"wallet"`
	PeerID         string             `json:"peer_id"`
	Expired        bool               `json:"expired"`
	IdentityStatus string             `json:"identity_status"`
	Contacts       []linuxChatContact `json:"contacts"`
}

type linuxChatSession struct {
	Wallet string
	Token  string
}

// The current engine has one identity per process.
// Hold the independent chat storage lock until exit.
var chatProcessLock func()

func privateChatFile(path string, expected int) ([]byte, error) {

	info, err := os.Lstat(path)

	if err != nil {
		return nil, err
	}

	if !info.Mode().IsRegular() ||
		info.Mode().Perm() != 0600 ||
		info.Size() != int64(expected) {

		return nil, errors.New("Unsafe chat storage file")
	}

	data, err := os.ReadFile(path)

	if err != nil || len(data) != expected {
		return nil, errors.New("Invalid chat storage file")
	}

	return data, nil
}

func writeNewChatFile(path string, data []byte) error {

	f, err := os.OpenFile(
		path,
		os.O_WRONLY|os.O_CREATE|os.O_EXCL,
		0600,
	)

	if err != nil {
		return err
	}

	defer f.Close()

	if _, err := f.Write(data); err != nil {
		return err
	}

	if err := f.Sync(); err != nil {
		return err
	}

	if err := f.Close(); err != nil {
		return err
	}

	return syncDirectory(filepath.Dir(path))
}

func deriveChatHistoryKey(
	secret, salt []byte,
	address string,
) ([]byte, error) {

	if len(secret) == 0 ||
		len(salt) != 32 ||
		!validSendAddress(address) {

		return nil, errors.New("Invalid chat key inputs")
	}

	reader := hkdf.New(
		sha256.New,
		secret,
		salt,
		[]byte(
			"AURUM/Linux/Testnet2/ChatHistory/v1/"+address,
		),
	)

	key := make([]byte, 32)

	if _, err := io.ReadFull(reader, key); err != nil {
		clear(key)
		return nil, err
	}

	return key, nil
}

func chatHistorySalt(root string) ([]byte, error) {

	path := filepath.Join(root, "history-salt-v1")

	salt, err := privateChatFile(path, 32)

	if err == nil {
		return salt, nil
	}

	if !os.IsNotExist(err) {
		return nil, err
	}

	entries, err := os.ReadDir(root)

	if err != nil {
		return nil, err
	}

	if len(entries) != 0 {
		return nil, errors.New(
			"History salt missing. Existing data preserved.",
		)
	}

	salt = make([]byte, 32)

	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}

	if err := writeNewChatFile(path, salt); err != nil {
		return nil, err
	}

	return salt, nil
}

func chatCall(
	token, method, path string,
	payload any,
) (string, error) {

	body := ""

	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return "", err
		}
		body = string(raw)
	}

	if len(body) > 16384 {
		return "", errors.New("Chat request too large")
	}

	result := engine.Request(
		method, path, token, body,
	)

	var response struct {
		Status int    `json:"status"`
		Body   string `json:"body"`
	}

	if err := json.Unmarshal(
		[]byte(result), &response,
	); err != nil {
		return "", errors.New("Invalid engine response")
	}

	if response.Status < 200 ||
		response.Status >= 300 {

		msg := strings.TrimSpace(response.Body)

		if len(msg) > 300 {
			msg = msg[:300]
		}

		return "", fmt.Errorf(
			"Chat error %d: %s",
			response.Status, msg,
		)
	}

	return response.Body, nil
}

func (s *linuxChatSession) state() (linuxChatState, error) {

	var state linuxChatState

	body, err := chatCall(
		s.Token, "GET", "/state", nil,
	)

	if err != nil {
		return state, err
	}

	if err := json.Unmarshal(
		[]byte(body), &state,
	); err != nil {
		return state, err
	}

	if state.Wallet != s.Wallet ||
		state.PeerID == "" {

		return state, errors.New("Chat identity mismatch")
	}

	return state, nil
}

var chatTokenPattern = regexp.MustCompile(
	`\b[0-9a-f]{64}\b`,
)

func startLinuxChat(
	dir, address string,
	password []byte,
) (*linuxChatSession, error) {

	secret, err := unlockWallet(dir, address, password)

	if err != nil {
		return nil, err
	}

	defer clear(secret)

	base := filepath.Join(
		filepath.Dir(dir), "chat-linux",
	)

	release, err := walletOperationLock(base, address)

	if err != nil {
		return nil, errors.New(
			"Another chat session is active",
		)
	}

	keepLock := false

	defer func() {
		if !keepLock {
			release()
		}
	}()

	root := filepath.Join(base, address)

	if err := ensureVaultDir(root); err != nil {
		return nil, err
	}

	salt, err := chatHistorySalt(root)

	if err != nil {
		return nil, err
	}

	historyKey, err := deriveChatHistoryKey(
		secret, salt, address,
	)

	if err != nil {
		return nil, err
	}

	defer clear(historyKey)

	if fmt.Sprintf(
		"%x", sha256.Sum256(caPEM),
	) != caHash {

		return nil, errors.New("Public CA hash mismatch")
	}

	caPath := filepath.Join(root, "directory-ca.crt")

	old, err := privateChatFile(
		caPath, len(caPEM),
	)

	if os.IsNotExist(err) {

		if err := writeNewChatFile(
			caPath, caPEM,
		); err != nil {
			return nil, err
		}

	} else if err != nil ||
		!bytes.Equal(old, caPEM) {

		return nil, errors.New("Stored CA mismatch")
	}

	// Once Start is attempted, retain the process lock.
	// Restart the application if engine initialization fails.
	keepLock = true
	chatProcessLock = release

	page, err := engine.Start(
		root,
		caPath,
		string(secret),
		base64.StdEncoding.EncodeToString(historyKey),
	)

	clear(secret)
	clear(historyKey)

	if err != nil {
		return nil, errors.New(
			"Chat engine could not start. Restart AURUM.",
		)
	}

	// Discover the native session token from the
	// engine-generated page, then verify it locally.
	// Never display or persist this token.
	for _, token := range chatTokenPattern.FindAllString(
		page, 32,
	) {

		s := &linuxChatSession{
			Wallet: address,
			Token:  token,
		}

		if _, err := s.state(); err == nil {
			return s, nil
		}
	}

	return nil, errors.New(
		"Chat session verification failed. Restart AURUM.",
	)
}

func newLinuxChat(
	w fyne.Window,
	target func() string,
) fyne.CanvasObject {

	dir, dirErr := walletVaultDir()

	var session *linuxChatSession
	var current linuxChatState

	busy := false
	attempted := false

	identity := widget.NewLabel("Chat inactive")
	identity.Wrapping = fyne.TextWrapBreak

	status := widget.NewLabel(
		"Activate Chat using your saved wallet.",
	)

	status.Wrapping = fyne.TextWrapBreak

	peerStatus := widget.NewLabel("")
	peerStatus.Wrapping = fyne.TextWrapBreak

	contacts := widget.NewSelect(nil, nil)
	contacts.PlaceHolder = "Select contact"

	known := map[string]linuxChatContact{}
	options := []string{}
	updatingContacts := false
	contactList := widget.NewList(
		func() int { return len(options) },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(i widget.ListItemID, obj fyne.CanvasObject) {
			label := obj.(*widget.Label)
			if i < 0 || i >= len(options) {
				label.SetText("")
				return
			}
			label.SetText(chatContactCaption(known[options[i]]))
			label.Truncation = fyne.TextTruncateEllipsis
		},
	)
	contactList.OnSelected = func(i widget.ListItemID) {
		if updatingContacts || i < 0 || i >= len(options) {
			return
		}
		contacts.SetSelected(options[i])
	}

	lookup := widget.NewEntry()
	lookup.SetPlaceHolder("Contact aur1... address")

	alias := widget.NewEntry()
	alias.SetPlaceHolder("Contact alias")

	message := widget.NewMultiLineEntry()
	message.SetPlaceHolder("Write an encrypted message")
	message.SetMinRowsVisible(2)

	history := container.NewVBox()
	scroll := container.NewVScroll(history)
	scroll.SetMinSize(fyne.NewSize(220, 150))
	lastTranscript := [32]byte{}
	clearTranscript := func() {
		lastTranscript = [32]byte{}
		history.Objects = nil
		history.Refresh()
	}
	renderContact := func() {
		c, ok := known[contacts.Selected]
		if !ok {
			clearTranscript()
			peerStatus.SetText("Select a contact")
			return
		}
		state := "Offline / connecting"
		if c.Connected {
			state = "Connected"
		}
		if c.Expired {
			state = "Certificate expired"
		}
		if c.DeviceChanged {
			state = "Device changed - verification required"
		}
		if c.Status != "" {
			state += " | " + c.Status
		}
		if c.HistoryError || c.OutboxError {
			state += " | Encrypted storage error"
		}
		peerStatus.SetText(c.Alias + " | " + state + "\n" + c.Wallet)
		// Avoid rebuilding the transcript or moving its scroll on idle polls.
		raw, err := json.Marshal(struct {
			Wallet   string
			Messages []linuxChatMessage
			Outbox   []linuxQueuedMessage
		}{c.Wallet, c.Messages, c.Outbox})
		if err != nil {
			clearTranscript()
			return
		}
		digest := sha256.Sum256(raw)
		if digest == lastTranscript {
			return
		}
		lastTranscript = digest
		items := make([]fyne.CanvasObject, 0, len(c.Messages)+len(c.Outbox))
		for _, m := range chatTimeline(c) {
			items = append(items, chatBubble(m.Label, m.Time, m.Text, m.Outgoing))
		}
		if len(items) == 0 {
			items = append(items, widget.NewLabel("No messages yet"))
		}
		history.Objects = items
		history.Refresh()
		scroll.ScrollToBottom()
	}

	contacts.OnChanged = func(string) {
		renderContact()
	}

	render := func(s linuxChatState) {

		current = s

		identity.SetText(
			"Chat identity: " + s.Wallet +
				"\nStatus: " + s.IdentityStatus +
				"\nPeer: " + s.PeerID,
		)

		previous := contacts.Selected

		known = map[string]linuxChatContact{}

		previousOptions := strings.Join(options, string(rune(0)))
		options = nil

		for _, c := range s.Contacts {

			label := c.Alias + " | " + c.Wallet

			known[label] = c

			options = append(options, label)
		}

		updatingContacts = true
		contacts.SetOptions(options)
		contactList.Refresh()

		if _, ok := known[previous]; ok {

			contacts.SetSelected(previous)

		} else if len(options) > 0 {

			contacts.SetSelected(options[0])

		} else {

			contacts.ClearSelected()
		}

		if previousOptions != strings.Join(options, string(rune(0))) || previous != contacts.Selected {
			contactList.UnselectAll()
			for i, label := range options {
				if label == contacts.Selected {
					contactList.Select(i)
					break
				}
			}
		}
		updatingContacts = false
		renderContact()
	}

	run := func(
		action func() error,
		success string,
	) {

		if busy || session == nil {
			return
		}

		busy = true

		active := session

		go func() {

			err := action()
			s, stateErr := active.state()

			fyne.Do(func() {

				busy = false

				if stateErr == nil {
					render(s)
				} else {
					peerStatus.SetText(
						"State unavailable - refresh before sending",
					)
					current = linuxChatState{}
					known = map[string]linuxChatContact{}
					contacts.ClearSelected()
					options = nil
					contactList.UnselectAll()
					contactList.Refresh()
					clearTranscript()
				}

				if err != nil {
					status.SetText(err.Error())
					return
				}

				if stateErr != nil {
					status.SetText(stateErr.Error())
					return
				}

				if success != "" {
					status.SetText(success)
				}
			})
		}()
	}

	activate := widget.NewButton(
		"Activate Chat",
		func() {

			if busy || session != nil {
				return
			}

			if attempted {
				status.SetText(
					"Restart AURUM before another activation.",
				)
				return
			}

			address := target()

			if dirErr != nil ||
				!validSendAddress(address) {

				status.SetText("Select a saved wallet")
				return
			}

			if _, err := readVault(
				dir, address,
			); err != nil {

				status.SetText("Select a local saved wallet")
				return
			}

			password := widget.NewPasswordEntry()

			password.SetPlaceHolder("Wallet password")

			dialog.ShowForm(
				"Activate Chat for "+address,
				"Activate",
				"Cancel",
				[]*widget.FormItem{
					widget.NewFormItem("Password", password),
				},
				func(ok bool) {

					pw := []byte(password.Text)
					password.SetText("")

					if !ok {
						clear(pw)
						return
					}

					if target() != address {
						clear(pw)
						status.SetText("Wallet selection changed")
						return
					}

					busy = true
					attempted = true

					status.SetText(
						"Starting encrypted chat engine...",
					)

					go func() {

						defer clear(pw)

						s, err := startLinuxChat(
							dir, address, pw,
						)

						fyne.Do(func() {

							busy = false

							if err != nil {
								status.SetText(err.Error())
								return
							}

							session = s

							status.SetText(
								"Chat started. Publish identity to be discoverable.",
							)

							run(func() error {
								return nil
							}, "")

							go func() {

								ticker := time.NewTicker(
									2 * time.Second,
								)

								defer ticker.Stop()

								for range ticker.C {

									fyne.Do(func() {

										run(func() error {
											return nil
										}, "")
									})
								}
							}()
						})
					}()
				},
				w,
			)
		},
	)

	activate.Importance = widget.HighImportance

	publish := widget.NewButton(
		"Publish my Chat identity",
		func() {

			if session == nil || busy {
				return
			}

			dialog.ShowConfirm(
				"Publish Chat identity",
				"Publish the wallet address and signed peer certificate to the AURUM directory?",
				func(ok bool) {

					if !ok {
						return
					}

					run(func() error {

						_, err := chatCall(
							session.Token,
							"POST",
							"/directory/publish",
							nil,
						)

						return err

					}, "Identity published")
				},
				w,
			)
		},
	)

	copyAddress := widget.NewButton(
		"Copy my Chat address",
		func() {

			if session != nil {
				w.Clipboard().SetContent(session.Wallet)
			}
		},
	)

	add := widget.NewButton(
		"Find and add contact",
		func() {

			if busy || session == nil {
				return
			}

			address := strings.TrimSpace(lookup.Text)
			name := strings.TrimSpace(alias.Text)

			if !validSendAddress(address) ||
				address == session.Wallet ||
				!validAlias(name) {

				status.SetText(
					"Enter a valid address and contact alias",
				)

				return
			}

			run(func() error {

				_, err := chatCall(
					session.Token,
					"POST",
					"/directory/add",
					map[string]string{
						"wallet": address,
						"alias":  name,
					},
				)

				return err

			}, "Contact added or refreshed")
		},
	)

	send := widget.NewButton(
		"Send encrypted message",
		func() {

			if busy || session == nil {
				return
			}

			c, ok := known[contacts.Selected]

			if !ok ||
				current.Expired ||
				c.Expired ||
				c.DeviceChanged ||
				c.Status == "removed" ||
				c.HistoryError ||
				c.OutboxError {

				status.SetText(
					"Contact or identity unavailable for safe messaging",
				)

				return
			}

			draft := message.Text
			selected := contacts.Selected
			text := strings.TrimSpace(draft)

			if text == "" || len(text) > 4096 {

				status.SetText(
					"Enter a message up to 4096 bytes",
				)

				return
			}

			run(func() error {

				_, err := chatCall(
					session.Token,
					"POST",
					"/send",
					map[string]string{
						"wallet":  c.Wallet,
						"peer_id": c.PeerID,
						"text":    text,
					},
				)

				if err == nil {

					fyne.Do(func() {

						if contacts.Selected == selected && message.Text == draft {
							message.SetText("")
						}
					})
				}

				return err

			}, "Message accepted locally. Delivery status shown in conversation.")
		},
	)

	send.Importance = widget.HighImportance

	reconnect := widget.NewButton(
		"Reconnect",
		func() {

			if session == nil || busy {
				return
			}

			c, ok := known[contacts.Selected]

			if !ok || c.DeviceChanged {
				return
			}

			run(func() error {

				_, err := chatCall(
					session.Token,
					"POST",
					"/contacts/manage",
					map[string]string{
						"wallet": c.Wallet,
						"action": "reconnect",
					},
				)

				return err

			}, "Reconnect requested")
		},
	)

	refresh := widget.NewButton(
		"Refresh",
		func() {
			run(func() error { return nil }, "")
		},
	)

	// Keep the same widgets and session alive across all three pages.
	// Avoid dynamic accordion heights inside the conversation border.
	contactsPanel := container.NewBorder(
		heading("Contacts", 16), nil, nil, nil, contactList,
	)
	conversationHeader := container.NewVBox(
		heading("Conversation", 16), peerStatus,
		container.NewGridWithColumns(2, refresh, reconnect),
	)
	composer := container.NewVBox(message, send)
	conversation := container.NewBorder(conversationHeader, composer, nil, nil, scroll)
	split := container.NewHSplit(contactsPanel, conversation)
	split.SetOffset(0.29)
	identityNote := widget.NewLabel("Unlock your saved wallet to open Chat. Publish the signed identity if needed. Restart AURUM to stop Chat or change its identity.")
	identityNote.Wrapping = fyne.TextWrapWord
	identityPage := container.NewVScroll(container.NewVBox(
		heading("Chat identity", 18), identityNote, identity, activate,
		publish, copyAddress,
	))
	contactNote := widget.NewLabel("Enter the public AUR address and a local alias. After adding a contact, return to Conversations.")
	contactNote.Wrapping = fyne.TextWrapWord
	addPage := container.NewVScroll(container.NewVBox(
		heading("Add contact", 18), contactNote, lookup, alias, add,
	))
	pages := container.NewAppTabs(
		container.NewTabItem("Conversations", split),
		container.NewTabItem("Identity", identityPage),
		container.NewTabItem("Add contact", addPage),
	)
	pages.SelectIndex(1)
	return container.NewBorder(heading("Encrypted P2P Chat", 20), status, nil, nil, pages)
}
