# kuku: ask ChatGPT about your WhatsApp group

kuku is a small program that runs on your PC. It reads **one** WhatsApp group that you choose
and lets ChatGPT look through it. You ask ChatGPT a question, and it answers using the real
messages from your group. You no longer need to copy and paste.

```
Your phone (WhatsApp)  →  kuku on your PC  →  Tailscale (secure link)  →  ChatGPT
                          saves only your
                          chosen group
```

- **It's live.** New messages are saved within a few seconds, so ChatGPT sees them straight away.
- **It only reads.** kuku cannot send messages and never looks at your other chats.
- **It runs on your PC.** Your messages are saved in a folder on your PC, not on someone else's server.

---

## What you need

- A **Windows 10 or 11 PC**. It must be switched on whenever you want to ask questions.
- **WhatsApp** on your phone, and you must be a member of the group.
- **ChatGPT on a paid plan that has "Developer mode"** (you check this in Step 4).
- A free **Tailscale** account. You can sign in with Google, Microsoft or GitHub.
- About **15 minutes**.

---

## One-time setup

### Step 1: Put kuku on your PC

1. Make a new folder, for example `C:\kuku`.
   Don't use "Program Files", because kuku needs to save files next to itself.
2. Copy **kuku.exe** into that folder.
3. If Windows shows **"Windows protected your PC"** when you open it, click **More info → Run anyway**.
   Windows says this about any program it doesn't recognise yet.

### Step 2: Install Tailscale (the secure link)

ChatGPT runs on the internet, not on your PC. Tailscale gives your PC a safe, fixed
web address so ChatGPT can reach kuku.

1. Go to **https://tailscale.com/download**, download the Windows version and install it.
2. Open Tailscale from the icon near the clock and **log in**.
3. Leave it running. It starts with Windows by itself.

### Step 3: Start kuku and link WhatsApp

1. **Double-click kuku.exe.** A black window opens and shows a QR code.
2. On your phone, open **WhatsApp → Settings (or ⋮ on Android) → Linked devices → Link a device**.
3. Point your phone's camera at the QR code.
   If it won't scan, open the picture `kuku-data\qr.png` and scan that instead.
4. kuku shows a numbered list of your groups. **Type the number of your group and press Enter.**
   If the list is long, you can type part of the group's name to shorten it.
5. **The first time only**, Tailscale may print a link asking you to **enable Funnel**.
   Funnel is the part that lets ChatGPT reach your PC. Open that link, click **Enable**,
   then go back to the kuku window.
6. When kuku is ready, it shows a box like this:

   ```
   ✔ kuku is running. Keep this window open (you can minimise it).
     Group:     Weekend Plans
     ChatGPT link (keep it private):
     https://your-pc.tailXXXX.ts.net/1a2b3c.../mcp
     (already copied — just paste it into ChatGPT)
   ```

   The link has been copied for you. It is also saved in `kuku-data\chatgpt-link.txt`.

On your phone, "kuku" now appears under Linked devices. WhatsApp also sends kuku some of the
group's older messages. That can take a few minutes, and the window says when they arrive.

### Step 4: Add kuku to ChatGPT

Do this on **chatgpt.com in a web browser**. ChatGPT sometimes renames these menus, so look for
words like "Apps", "Connectors" or "Plugins".

1. Click your name → **Settings → Apps → Advanced settings**, and turn on **Developer mode**.
   *If you can't find Developer mode, your ChatGPT plan probably doesn't include it.
   kuku can't connect to ChatGPT without it.*
2. Click **Create app** and fill in:
   - **Name:** `kuku WhatsApp`
   - **Description:** `Reads my WhatsApp group`
   - **MCP Server URL:** paste your kuku link
   - **Authentication:** `No authentication`. The long secret code in your link does the protecting.
   - Tick the box that says you understand the risk, then click **Create**.
3. Open a **new chat**. Click **+**, find **Developer mode**, and switch **kuku WhatsApp** on.
4. Ask something, for example: *"What happened in my WhatsApp group today?"*
   The kuku window shows a line such as `ChatGPT searched for "..."` each time ChatGPT uses it.

### Step 5 (optional): Start kuku automatically with Windows

1. Open your kuku folder, click the **address bar** at the top, type `cmd` and press **Enter**.
2. In the black window that opens, type `kuku autostart` and press **Enter**.

From now on kuku starts by itself (minimised) when you log in. To undo this, type `kuku autostart off`.

---

## Using it every day

- Keep the kuku window open. You can minimise it.
- While kuku is running, your PC won't go to sleep, so it can keep receiving messages.
  The screen can still turn off.
- In ChatGPT, make sure **kuku WhatsApp** is switched on in the chat, then just ask. Some examples:
  - "Summarise what was discussed in the group yesterday."
  - "What did Ravi say about the trip budget?"
  - "Did anyone mention the meeting time this week?"
  - "Who has been most active this month?"
- **Want the very latest messages?** Within the same chat, ChatGPT sometimes reuses what it
  already looked up. Say **"check again"** and it will look up the newest messages.

### Does it really update live?

| Situation | What happens |
|---|---|
| Someone posts in the group | Saved within seconds. ChatGPT can see it at once. |
| Someone edits or deletes a message | kuku updates or removes it too. |
| Your PC is off or kuku is closed | Nothing is saved and ChatGPT can't reach kuku. When kuku starts again, WhatsApp sends the messages it missed. |
| Your phone has been offline for 14+ days | WhatsApp unlinks all linked devices, kuku included. Run `kuku reset` and link it again. |
| Very old messages | kuku only has what WhatsApp sent when you linked it (recent history), plus everything after that. |
| Photos, videos, voice notes | kuku saves what they are and their caption, but not what's in them. |

---

## Fixing problems

**How to run a kuku command:** open your kuku folder, click the address bar, type `cmd`, press **Enter**,
then type the command (for example `kuku show-link`) and press **Enter**.

| Problem | What to do |
|---|---|
| The QR code won't scan | Make the window bigger, or open `kuku-data\qr.png` and scan that. Codes change every ~20 seconds. Scan the newest one. |
| "kuku seems to be running already" | Another kuku window is open. Close it. Only one kuku can run at a time. |
| "Tailscale is not installed" or "not connected" | Open Tailscale from the icon near the clock, log in, then close kuku and start it again. |
| ChatGPT says it can't reach the app | Check that your PC is on, the kuku window is open and Tailscale is connected. Run `kuku show-link` and make sure ChatGPT has the same link. |
| ChatGPT answers without using the group | Switch **kuku WhatsApp** on in that chat (the **+** menu), and say "in my WhatsApp group" in your question. |
| ChatGPT says kuku is "logged out" | Run `kuku reset`, then start kuku and scan the QR code again. |
| You want a different group | Run `kuku reset`, start kuku again and choose the new group. Your ChatGPT link stays the same. |
| You think someone else has your link | Run `kuku new-link`, restart kuku, then put the new link into your ChatGPT app's settings. |
| Something else | Close kuku and start it again. Most hiccups fix themselves, because kuku reconnects automatically. |

---

## Moving kuku to another PC

1. On the new PC, follow **One-time setup** again with just **kuku.exe**.
2. **Don't copy the `kuku-data` folder.** It holds your WhatsApp login.
3. On your phone, remove the old "kuku" from **Linked devices**.
4. In ChatGPT, replace the old link with the new one.

Only run kuku on **one PC at a time**.

---

## Good to know (safety and privacy)

- **The `kuku-data` folder is private.** It contains your WhatsApp login and the group's messages.
  Never share it or upload it anywhere.
- **Your ChatGPT link works like a key.** Anyone who has it can read the group through kuku, so keep it to yourself.
- **When you ask about the group, the matching messages are sent to OpenAI (ChatGPT).**
  To stop OpenAI training on them, go to ChatGPT **Settings → Data controls** and turn off
  "Improve the model for everyone".
- **kuku uses an unofficial way to connect to WhatsApp**, as many WhatsApp tools do.
  There's a small chance WhatsApp could restrict an account that uses such tools.
  Because kuku only reads and never sends, the risk is low, but it isn't zero.
- If the group has **Advanced Chat Privacy** turned on, its members have asked that the chat
  not be used with AI tools. Please respect that and don't use kuku for that group.

---

## All commands

| Command | What it does |
|---|---|
| `kuku` (or double-click) | Start kuku. The first time, it links WhatsApp and asks you to choose the group. |
| `kuku show-link` | Show your ChatGPT link and copy it. |
| `kuku new-link` | Make a new secret link. The old one stops working. |
| `kuku reset` | Unlink WhatsApp and delete the saved messages, to start over or change group. |
| `kuku autostart` | Start kuku automatically when you log in to Windows. |
| `kuku autostart off` | Stop starting automatically. |

---

## For techies: building kuku.exe yourself

You only need this if you have the source code but no `kuku.exe`.

1. Install **Go** from https://go.dev/dl/.
2. Double-click **build.cmd** in the kuku folder (or run `go build -o kuku.exe .`).

| File | What it is |
|---|---|
| `main.go` | Starting kuku, the commands, the status box |
| `whatsapp.go` | Linking to WhatsApp, choosing the group, saving its messages |
| `store.go` | The local message database (`kuku-data\messages.db`) |
| `mcpserver.go` | The three read-only tools ChatGPT uses: `get_status`, `search_messages`, `get_messages` |
| `tunnel.go` | Turning on Tailscale Funnel and building the link |
| `kuku_test.go` | Automated tests (`go test .`) |

Main libraries: [whatsmeow](https://github.com/tulir/whatsmeow) (WhatsApp) and the official
[MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk) (ChatGPT connection).
