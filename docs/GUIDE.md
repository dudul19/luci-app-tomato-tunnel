# Tomato Tunnel Guide

**English** · [Bahasa Indonesia](GUIDE.id.md)

For the latest version; what each version added is in [Version history](#20-version-history).

## Contents

1. [What it is](#1-what-it-is)
2. [Requirements](#2-requirements)
3. [Install](#3-install)
4. [Quick start](#4-quick-start)
5. [Account types](#5-account-types)
6. [Accounts tab](#6-accounts-tab)
7. [Dashboard tab](#7-dashboard-tab)
8. [Modes: Manual, Fallback, Auto, Balance](#8-modes-manual-fallback-auto-balance)
9. [Balance](#9-balance)
10. [Change IP](#10-change-ip)
11. [Usage tab](#11-usage-tab)
12. [Settings](#12-settings)
13. [Rules](#13-rules)
14. [Telegram bot](#14-telegram-bot)
15. [Log tab](#15-log-tab)
16. [Update](#16-update)
17. [Payload tags](#17-payload-tags)
18. [CPU and RAM](#18-cpu-and-ram)
19. [Common problems](#19-common-problems)
20. [Version history](#20-version-history)

---

## 1. What it is

A tunnel client for OpenWrt and ImmortalWrt, controlled from LuCI (**Services › Tomato Tunnel**) or a Telegram bot. Every device on the router goes through the tunnel, no app needed.

- **SSH**: Payload, TLS/SNI, WebSocket, Enhanced and SlowDNS.
- **ZiVPN**: host, port and password.
- **Xray**: VLESS, VMess, Trojan, built in.
- **Zashboard**: live traffic, connections, rules and log, built in.

## 2. Requirements

- OpenWrt or ImmortalWrt **23.05 or newer**.
- Architectures: `aarch64_generic`, `aarch64_cortex-a53`, `aarch64_cortex-a72`, `arm_cortex-a7`, `arm_cortex-a7_neon-vfpv4`, `arm_cortex-a9`, `arm_cortex-a9_vfpv3-d16`, `arm_cortex-a15_neon-vfpv4`, `mipsel_24kc`, `mips_24kc`, `x86_64`.
- About **16 MB** flash and **64 MB** RAM free. Xray and Zashboard are included, no add-on.

Check your architecture:

```sh
cat /etc/apk/arch        # OpenWrt 25.x and newer
opkg print-architecture  # OpenWrt 23.05 and 24.10
```

## 3. Install

1. Download the file for your router from **Releases** and copy it to `/tmp` on the router.
2. Install:

   ```sh
   apk add --allow-untrusted /tmp/luci-app-tomato-tunnel_1.9.2_aarch64_generic.apk   # OpenWrt 25.x
   opkg install /tmp/luci-app-tomato-tunnel_1.9.2_aarch64_generic.ipk                # OpenWrt 23.05 / 24.10
   ```

3. Open **Services › Tomato Tunnel**.

> With OpenClash or PassWall, never run both in TUN mode. Set Tomato Tunnel to **SOCKS5 only** and use `127.0.0.1:1080` there.

### Uninstall

Tunnel, bot, routes and firewall are cleaned up automatically. No reboot needed.

```sh
apk del luci-app-tomato-tunnel       # OpenWrt 25.x
opkg remove luci-app-tomato-tunnel   # OpenWrt 23.05 / 24.10
```

Accounts and settings are kept. To remove them:

```sh
rm -f /etc/config/tomato-tunnel
rm -rf /etc/tomato-tunnel
```

If OpenClash or PassWall acts up, restart it once.

## 4. Quick start

1. **Accounts › + Add account**, or **Import** and paste a link or your seller's account message.
2. **Test first**, then **Save & connect**.
3. **Dashboard** shows **Connected** when the LAN goes through the tunnel.

To connect at boot: **Settings › General › Start on boot**.

## 5. Account types

### SSH

| Type | What it does |
|---|---|
| SSH Direct | Plain SSH |
| SSH + Payload | HTTP payload first |
| SSH + Payload + Enhanced | Payload sent in parts at `[split]` |
| SSH + TLS | TLS with SNI, then SSH |
| SSH + Payload + TLS (+ Enhanced) | TLS, then payload, then SSH |
| SSH + SlowDNS | SSH over DNS (dnstt) |
| SSH + Payload + SlowDNS | Payload through SlowDNS |

Fields:

- **Bug host**: TLS SNI and `[bug]` in the payload.
- **Payload text**: see [section 17](#17-payload-tags).
- **Server host**, **Bug host**, **Remote proxy** accept `[rotate=a;b;c]` or `[random=a;b;c]`.
- **[split] delay**: pause between payload parts (default 1000 ms).
- **Remote proxy**: connect through `ip:port`.
- **UDPGW port**: UDP for games and calls (default `7300`, `0` = off).
- **Allow insecure**: skip the certificate check (on by default, usual for bug hosts).
- **SlowDNS**: NS, public key, record type, resolver, EDNS0 size and KCP window.
  - **Record type**: Automatic tries each type. TXT, NULL, CNAME, HTTPS, SVCB, DNSKEY, A, AAAA, NS, MX, SRV.
  - **Resolver**: **Auto** (operator DNS from the modem), Cloudflare DoH, or a custom one (`1.2.3.4`, `1.2.3.4:53`, `https://…`, `dot:host:853`).
  - **EDNS0 size** (512–4096, default 1400) and **KCP window** (default 512): leave the defaults.
  - **UDP sockets** (1, 2 or 4, default 1): UDP ports for queries. Faster on some networks, stalls on others.
  - **Extra polls** (0–4, default 1): extra queries per answer. More = faster download, but a busy resolver may drop them.

Old Dropbear servers: **Settings › Network › SSH compatibility** (Auto handles them).

### ZiVPN

Host, UDP port, password. TCP and UDP.

### Xray

VLESS, VMess or Trojan over TCP, WebSocket, HTTPUpgrade, gRPC or XHTTP, with TLS or none. TCP and UDP. Paste the link in **Import from link**.

- **Over SlowDNS**: Xray over DNS (Tomato 3.8+ servers), with WebSocket, HTTPUpgrade or XHTTP. Same fields as SSH SlowDNS.
- **Payload**: the payload goes first, then Xray's own request. TCP, WebSocket or HTTPUpgrade with Security None or TLS (not gRPC, XHTTP or SlowDNS).
  - **Enhanced**: sent in parts at `[split]`, replies dropped until `101`.
  - **Send payload** (TLS only): **Inside TLS** (usual) or **Before TLS**.
  - **Bug host**, **Payload text** (same tags as SSH, empty = a simple GET), **[split] delay**, **Remote proxy**, **User-Agent**.
  - Real server in **Address**, bug host in **Bug host** / **SNI**.

### Fields in every account

- **Go out through**: the modem this account uses. **Auto** with one modem, or pick the interface (e.g. `wan (wwan0)`, `hp (usb0)`).
- **Balance weight**: share in Balance, 1–5.
- **Expires on**: reminder before the end; expired accounts are skipped.
- **Show on Dashboard**: off = spare account, never used by Fallback, Auto or Balance.

## 6. Accounts tab

- **Mode**: Manual, Fallback, Auto, Balance. The bolt icon tests every account with a real login.
- **+ Add account**, **Import**, **Share link**, **Backup / restore** (.json), and per account **Edit**, **Delete**, **Test**.
- Click a card to switch without dropping. Drag to reorder; Fallback follows this order.
- Card colours: SSH teal, SlowDNS purple, ZiVPN orange, VLESS blue, VMess indigo, Trojan pink.

## 7. Dashboard tab

- **Status**: state, account, uptime, **Start / Restart / Stop / Change IP / Zashboard**.
- **Numbers**: live speed, downloaded, uploaded, ping, today. The public IP is partly hidden.
- **Site check**: Google, YouTube, WhatsApp, Instagram, TikTok and Netflix through the tunnel, every 5 minutes while the page is open.
- **Modems**: IP and Change IP per modem (with more than one).
- **Balance**: speed, share, ping and connections per account (Balance mode).

Switching accounts and the mode is in the [Accounts tab](#6-accounts-tab) or in Zashboard.

### Zashboard

Live traffic, connections, rules and log, built in. Replaces the Connections tab of 1.8.x.

- Open it with the **Zashboard** button on the Dashboard. It opens already connected, no setup screen.
- **Proxies**: switch account, mode and group choices. **Connections**: device, site, account, rule, speed; close one or all. **Rules**: the rules in use. **Logs**: the tunnel log.
- **Settings › Zashboard**: **Clash API** on/off (off = no extra RAM), **Listen on** LAN or the router only, **Port** (default `9696`), **Secret** (made on first start).
- WAN stays closed by the firewall. Buttons that do not apply to Tomato Tunnel (core upgrade, TUN, ports, GEO update…) are hidden.

## 8. Modes: Manual, Fallback, Auto, Balance

| Mode | What it does |
|---|---|
| **Manual** | Stays on one account. |
| **Fallback** | Next account after 3 failed reconnects. Goes back to the chosen one when it works again (checked every 5 min). |
| **Auto** | Moves to an account at least 20 ms faster (every 5 min). |
| **Balance** | Several accounts at once share the traffic. |

## 9. Balance

Several accounts run at once (on different modems if you like), and LAN connections are spread over them.

### Several modems

Each modem needs its own interface (**Network › Interfaces**) with **Use default gateway** on and a **different gateway metric** (e.g. `wan` 10, `hp` 20). **Status › Routes** must show one `default` per modem.

### Steps

1. Set **Go out through** per account (A → `wan`, B → `hp`).
2. Optional: **Balance weight**, higher for the faster modem.
3. **Dashboard**: choose **Balance**, click cards to add or remove them (dashed border = in Balance).
4. **Start**.

### How it works

- New connections take turns by weight (weights 3 and 1: A, A, B, A…).
- UDP is shared per flow. UDP accounts: Xray, ZiVPN, SSH with UDPGW.
- YouTube stays on one account, so videos do not break.
- The account with the best ping becomes the main one (changes at most every 10 minutes).
- An account that fails 2 checks is skipped until it works again.
- All Xray accounts share **one Xray process** (saves ~40 MB RAM per extra account).

**Balance: same account per site** (Settings › General): keeps each site on one account for 10 minutes, for banks and games. Off by default.

### Good to know

- One connection gets one account's speed; speed adds up with many connections.
- One account on two modems = two IPs; an account limited to one IP may get locked.
- SlowDNS gets a small share; better kept as a spare.

## 10. Change IP

**Settings › Change IP** asks the operator for a new IP, then the tunnel reconnects.

| Method | How |
|---|---|
| Restart interface | `ifdown` / `ifup` (most RNDIS/QMI modems) |
| Airplane mode (AT) | AT commands on the modem port (**Detect** finds it) |
| ModemManager | `mmcli` off / on |
| HiLink / Orbit | Network scan through the modem web API: the modem leaves the network and joins again |
| Android phone (ADB) | Airplane mode on the tethered phone |

- **+ Add modem**: each modem has its own method, interface, schedule and IP ranges.
- **Interface**: this modem's interface (**Network › Interfaces**). Must be right.
- **Wait in between**: how long the modem stays off, at least 1 second. Not used for HiLink.
- **Max tries**: try limit (1–20).
- **After failed connects**: change IP automatically after several failed connects.
- **Every (minutes)**: scheduled change every so many minutes (up to 10080 = 7 days), `0` = off. Runs while the tunnel is on; the next time shows in the modem list. Old hour settings are turned into minutes.
- **Keep trying until the IP is in**: the IP ranges wanted. Empty = any IP.

Example in the **Log** tab:

```
New IP 10.13.200.65 OK (was 10.21.4.7)
New IP 10.88.1.2 (was 10.13.200.65), not in 10.1-10.19 · try 2/10
```

### Example 1: just a new IP

- **Keep trying until the IP is in**: empty.
- **Max tries**: `1`.
- **Wait in between**: `5`.

### Example 2: a bug host that only works on some IPs

The bug host works on IPs **10.1–10.19** or **10.130–10.159**. **+ Add range** twice:

| From | To | Means column |
|---|---|---|
| `10.1` | `10.19` | 10.1.0.0 – 10.19.255.255 |
| `10.130` | `10.159` | 10.130.0.0 – 10.159.255.255 |

- Write the first two numbers; the rest is filled in.
- The IP matches when it is in **any** row.
- **Max tries**: `10` or more.
- Red **Means** column = wrong entry.

### Common mistakes

| Mistake | What happens | Right |
|---|---|---|
| Ranges filled in when you only want a new IP | Keeps changing until Max tries runs out, then reports a failure | Leave the ranges empty |
| `From` higher than `To`, e.g. `10.130` – `10.59` | Never matches (Means: *"To" is lower than "From"*) | `From` is the low number, `To` the high one |
| Only `From` = `10.1`, `To` empty | Read as a text prefix: also matches 10.10–10.19 and 10.100–10.199 | Fill in `To` too, or end with a dot: `10.1.` |
| Range too wide, e.g. `10.0` – `100.255` | Almost every IP matches, same as no range | Narrow it to the IPs that really work |
| **Max tries** `1` with ranges | One try only, almost always fails | `5`–`20` |
| **Interface** wrong or left at the default (`wwan`) while the modem is on `wan`/`eth1`/`usb0` | Modem IP is not read, a 10.x range never matches | Pick the modem's real interface |

### Which IP is checked

Matching either one is enough.

| IP | Example | From |
|---|---|---|
| Modem IP (local / CGNAT) | `10.13.200.65` | The modem interface on the router, or the web API for HiLink |
| Public IP | `182.6.40.90` | IP check sites (ip-api.com and others) through the modem |

Bug hosts usually depend on the **10.x modem IP**, so use 10.x ranges. The modem IP is in brackets in the log: `182.6.40.90 (10.13.200.65)`.

- **HiLink / Orbit** (e.g. the HiLink E3372): the IP is read from the modem web API, so fill in **Modem address**, username and password.
- Without a regular quota the public IP may be empty; ranges still work with the modem IP.

CIDR or a prefix in **From** alone:

| From | Means |
|---|---|
| `114.12.0.0/14` | 114.12.0.0 to 114.15.255.255 |
| `114.12.` | Every IP starting with 114.12. (end with a dot) |

## 11. Usage tab

Traffic per day, month, account and device (device needs TUN). **Period starts on day** = your renewal day. **Warn at (GB)** shows a quota notice. **Show all** lists every device.

## 12. Settings

### General

| Setting | What it does |
|---|---|
| Start on boot | Connect at boot |
| Profile selection | Manual / Fallback / Auto / Balance |
| Fallback: go back | Return to the chosen account when it works again |
| Block QUIC (UDP 443) | **Auto** (default): on, except for ZiVPN. Steadier YouTube; games and calls untouched |
| Balance: same account per site | See [section 9](#9-balance) |
| Warn before expiry | 1, 3 or 7 days |
| Connection check URL | Default `http://cp.cloudflare.com/generate_204` |
| Unified delay | Ping without handshakes |
| Check every / Failures before reconnect | Default 5 s / 3 |
| Parallel SSH sessions | 1–4 |

### Schedule

Each line: **time**, **days**, **action**, value, **until**.

- **Use account** / **Set mode** / **Set routing**: switch at the time, back at **until** (empty = stays).
- **Tunnel on/off**: **Off** = off in the window, **On only** = on only in the window.
- Windows may cross midnight. Uses the router clock.

| Example | Time | Days | Action | Value |
|---|---|---|---|---|
| Night account | 00:00 | Every day | Use account | Night account until 06:00 |
| Off while sleeping | 01:00 | Every day | Tunnel on/off | Off until 06:00 |
| Office hours only | 08:00 | Mon–Fri | Tunnel on/off | On only until 17:00 |
| Balance in the evening | 19:00 | Every day | Set mode | Balance until 23:00 |

### Network

| Setting | What it does |
|---|---|
| Traffic mode | **TUN** (recommended), TCP redirect, or SOCKS5 only |
| SOCKS5 port / listen | Default `127.0.0.1:1080` |
| Outgoing interface | Way out for accounts on Auto |
| DNS through the tunnel / DNS server | DNS over the tunnel, default `1.1.1.1` |
| Manage dnsmasq | Point dnsmasq at the tunnel DNS, restored on Stop. Also shows the device on Blocked rows |
| Router traffic through the tunnel | Speedtest, opkg, curl on the router use the tunnel too (default on) |
| Direct IPs / devices | Skip the tunnel, one per line |
| Direct sites, Indonesian IPs, ad blocking | Moved to [Rules](#13-rules); old settings are moved over automatically |
| Tailscale | See below |
| SSH compatibility | Auto / Legacy / Modern |

**Tailscale** (when installed on the router, TUN mode):

- Goes through the tunnel, no regular quota needed.
- LAN reaches 100.x addresses, LuCI opens over Tailscale.
- The router can be an exit node.
- Start it with `tailscale up --accept-dns=false`.

### Telegram, Appearance, About & update

- **Telegram**: [section 14](#14-telegram-bot).
- **Appearance**: six banners (Happy New Year is new), your own image (JPG/PNG/WebP, ~1200×200, max 500 KB), or none.
- **Zashboard**: [section 7](#zashboard).
- **About & update**: [section 16](#16-update).

## 13. Rules

**Settings › Rules** decides which sites go through the tunnel, leave directly through the modem, or are blocked. Works in every mode and for every protocol.

| Setting | What it does |
|---|---|
| Routing | **Rule**: use the rule list and groups. **Global**: everything to one place (Global uses: Tunnel, a group, one account or Direct); rules with the **Block** action (from any list, your own included) still block, other rules are skipped. Without Block rules, everything goes to Global uses. **Direct**: everything leaves through the modem without the tunnel, nothing is blocked, the tunnel stays connected. Also changeable in Zashboard (Rule / Global / Direct) and by Schedule |
| When nothing matches | Rule only. Where traffic goes when no rule matches: **Tunnel** (default), Direct, Block or one of your groups |
| Blocked sites | **Answer DNS with 0.0.0.0** (recommended): blocked at DNS, never uses the tunnel. Needs DNS through the tunnel and Manage dnsmasq. **Drop the connection only**: only the connection is dropped |

### Groups

A group lets some sites use another account, for example banks on account A and streaming on account B, at the same time, without Balance mode. Rules point at the group's name.

| Type | Account used |
|---|---|
| Select | Picked by you in the Groups table or in Zashboard › Proxies |
| Fastest | Lowest ping, checked every 5 minutes while the group is in use |
| Fallback | The first one that connects, top to bottom |

- A group holds accounts, **Tunnel** (the Dashboard account, or Balance), **Direct** or other groups.
- An account connects when a site needs it and disconnects after 5 minutes without use. An account already connected as the Dashboard account or in Balance is shared.
- At most 3 SSH / ZiVPN accounts stay connected for groups at a time. Xray accounts do not count.
- **When none works**: if every member fails, use Tunnel or Block.
- Up to 8 groups. Renaming a group updates the rules that use it; deleting a group moves its rules to Tunnel.

### Rule list

Checked from the top; the first match wins. Change the order with the arrow buttons.

| Type | Matches | Example |
|---|---|---|
| DOMAIN-SUFFIX | The domain and all its subdomains | `klikbca.com` |
| DOMAIN | Only that name | `api.example.com` |
| DOMAIN-KEYWORD | Site names containing the word | `ads` |
| IP-CIDR | One IP or a range | `10.0.0.0/8` |
| GEOIP | All Indonesian IPs | `ID` |
| DST-PORT | One port or a range | `5000-5100` |
| RULE-SET | A list from Rule-sets | `Ads` |

- **Action**: Tunnel, Direct, Block or a group name.
- **Add rule** takes several values at once, one per line.
- **Import Clash rules…**: paste the `rules:` part of a Clash config, or press **Choose file…** to read it from a config file (only `rules:` is taken, account passwords are not). Each group can stay a group (**Keep as group**, starting with Tunnel only; tick your accounts in Groups) or map to Tunnel, Direct or Block; `MATCH` becomes When nothing matches. Unsupported rules are skipped and listed. Add a RULE-SET under Rule-sets first.

### Rule-sets

Domain or IP lists from a link (`https://…`) or a file on the router.

- Formats: domain list, hosts, adblock (`||site^`), Clash list or Clash YAML (`payload:`).
- **Upload file…** copies a list from your phone or computer to `/etc/tomato-tunnel/lists/` and fills in the path. Text files up to 32 MB.
- **Check file** / **Test link** shows the format and the number of entries before saving.
- Kept on the router, so rules keep working when a link is down.
- Links are downloaded through the tunnel while it is connected, otherwise direct.
- **Update every**: 12 hours to 7 days, or only on **Update all**. A file on the router is read again when it changes.
- To change the entries: edit the list at its link or file, then **Update all**. The copy in `/etc/tomato-tunnel/rulesets/` is replaced on every update, do not edit it.
- Put your own files in `/etc/tomato-tunnel/lists/`; they are kept on sysupgrade.

### Example: block ads

1. **Add rule-set**: Name `Block`, Link `https://raw.githubusercontent.com/dudul19/rules-tomato-tunnel/main/rules/block.yaml`.
2. **Add rule**: Type RULE-SET, `Block`, Action **Block**.
3. Set **Routing** to Rule and **Blocked sites** to Answer DNS with 0.0.0.0, then **Save & Apply**.

List choices:

| List | Link | Entries | RAM |
|---|---|---|---|
| rules-tomato-tunnel Block: oisd big + extra ads and trackers (recommended) | `https://raw.githubusercontent.com/dudul19/rules-tomato-tunnel/main/rules/block.yaml` | ~225k | ~5 MB |
| oisd big | `https://big.oisd.nl/domainswild2` | ~214k | ~18 MB |
| oisd small (low-RAM routers) | `https://small.oisd.nl/domainswild2` | ~64k | ~6 MB |
| oisd nsfw (adult sites) | `https://nsfw.oisd.nl/domainswild2` | ~445k | ~38 MB |
| oisd nsfw small | `https://nsfw-small.oisd.nl/domainswild2` | ~16k | ~2 MB |

The oisd lists come from [oisd.nl](https://oisd.nl) (GPL-3.0), updated daily.

Ads served from the same domain as the content (for example YouTube ads) cannot be blocked through DNS.

### Example: ready lists (rules-tomato-tunnel)

[rules-tomato-tunnel](https://github.com/dudul19/rules-tomato-tunnel) has lists ready for Tomato Tunnel (Clash YAML format).

| Name | What is in it | Entries | Link |
|---|---|---|---|
| Direct | LAN and local addresses | 14 | `https://raw.githubusercontent.com/dudul19/rules-tomato-tunnel/main/rules/direct.yaml` |
| Bank | Banks, e-wallets, paylater, investing, local services | ~230 | `https://raw.githubusercontent.com/dudul19/rules-tomato-tunnel/main/rules/bank.yaml` |
| Block | Ads and trackers (oisd big plus extras) | ~225k | `https://raw.githubusercontent.com/dudul19/rules-tomato-tunnel/main/rules/block.yaml` |
| Streaming | YouTube, Netflix, TikTok, Spotify, live and video apps | ~400 | `https://raw.githubusercontent.com/dudul19/rules-tomato-tunnel/main/rules/streaming.yaml` |
| Games | Online games | ~1.6k | `https://raw.githubusercontent.com/dudul19/rules-tomato-tunnel/main/rules/games.yaml` |

Everything else goes through the tunnel, so it needs no list.

1. **Rule-sets › Add rule-set**: add the five lists above, with the Name exactly as in the table.
2. **Import Clash rules…**: paste these rules, then pick **Keep as group** for Bank, Streaming and Games:

   ```
   rules:
     - RULE-SET,Direct,DIRECT
     - RULE-SET,Bank,Bank
     - RULE-SET,Block,REJECT
     - RULE-SET,Streaming,Streaming
     - RULE-SET,Games,Games
     - MATCH,Tunnel
   ```

   DIRECT becomes Direct, REJECT becomes Block, Tunnel stays Tunnel.
3. **Groups**:
   - Add **Best Ping**: type Fastest with your accounts. It always uses the account with the lowest ping.
   - Edit Bank, Streaming and Games: type Select with Tunnel, Best Ping, your accounts and Direct, so each can be switched in Zashboard.
   - Suggested picks: Bank = Tunnel (Direct when a bank app refuses the VPN), Streaming = the account for video, Games = Best Ping.
4. **Routing** = Rule, **Blocked sites** = Answer DNS with 0.0.0.0, then **Save & Apply**.

Rule order matters: Direct on top keeps the router and LAN off the tunnel, Bank before Block keeps bank sites from being blocked.

### Example: banks and local sites direct

| Type | Value | Action |
|---|---|---|
| DOMAIN-SUFFIX | `klikbca.com` | Direct |
| GEOIP | `ID` | Direct |

## 14. Telegram bot

1. Create a bot with [@BotFather](https://t.me/BotFather), paste the token.
2. **Enable bot**, save.
3. **Pair new admin**, send the code to the bot.

Features: status, switch account/mode, Change IP, start/stop, usage, manage accounts, update, backup, reboot. Alerts: drop/return, switch, failed login, expiry, IP change, new device, update, daily report.

## 15. Log tab

Level (Info, Debug, Errors), auto-scroll, download, clear.

## 16. Update

**Settings › About & update** installs new releases from GitHub, settings kept. Channel Stable or Beta.

- Checked once a day. Notice only, never installs by itself.
- Downloads go through the tunnel when it is connected. Every file is downloaded and checked (SHA256) first, then installed in one go.

## 17. Payload tags

For SSH and Xray payloads. Case-insensitive. With Xray, leave the `Upgrade` header out unless the server answers it.

| Tag | Value |
|---|---|
| `[host]` `[port]` `[host_port]` | Server host, port, `host:port` |
| `[ip]` `[ip_port]` | Server IP, `ip:port` |
| `[bug]` `[sni]` | Bug host (empty: server host) |
| `[proxy]` `[proxy_host]` `[proxy_port]` | Remote proxy |
| `[method]` `[protocol]` `[ua]` | `CONNECT`, `HTTP/1.1`, User-Agent |
| `[raw]` | `CONNECT host:port HTTP/1.0` + empty line |
| `[netData]` | Same, without the empty line |
| `[ws_key]` | Random `Sec-WebSocket-Key` |
| `[crlf]` `[lf]` `[cr]` `[lfcr]` | Line breaks; repeat with `[crlf*2]` |
| `[split]` | Send in parts, pause = **[split] delay** |
| `[delay]` / `[instant_split]` | Split with 1.5 s / no pause |
| `[rotate]` / `[random]` | Several payloads, in turn / at random |
| `[rotate=a;b;c]` / `[random=a;b;c]` | One value per connect (also in host, bug host, proxy) |

Examples:

```
GET / HTTP/1.1[crlf]Host: [bug][crlf]Upgrade: websocket[crlf]Connection: Upgrade[crlf]Sec-WebSocket-Key: [ws_key][crlf]Sec-WebSocket-Version: 13[crlf][crlf]
```

```
HEAD / HTTP/1.1[crlf]Host: [bug][crlf][crlf]PATCH / HTTP/1.1[crlf]Host: [host][crlf]Upgrade: websocket[crlf][crlf][split]HTTP/1.1[crlf][crlf]
```

## 18. CPU and RAM

King3399 (RK3399, 2 GB), ImmortalWrt, TUN mode, rules off, Speedtest by Ookla from a LAN PC. 100 % = one core.

| Situation | RAM idle | CPU at full speed |
|---|---|---|
| Manual, SSH + TLS | ~31 MB | 124 % at 88 Mbps |
| Manual, Xray Trojan WS TLS | ~29 MB | 105 % at 93 Mbps |
| Balance, 2 Xray accounts | ~31 MB (1.7.1: ~105 MB) | 116 % at 94 Mbps |

- The line topped out at about 94 Mbps; the router had cores to spare.
- SSH and ZiVPN accounts add only a few MB. Tailscale ~35–50 MB.
- On S905X and similar, Balance at 80–100 Mbps can use 1.5–2 cores.
- Rule-sets: the 224 thousand-entry ad list adds about 18 MB. Not loaded while Routing is Direct.

## 19. Common problems

**Second modem fails with "network unreachable"**: same metric on both interfaces, or "Use default gateway" off. See [section 9](#9-balance).

**Speed test does not add up**: use a multi-connection test, keep "same account per site" off.

**"Login failed" on a card**: account locked, expired or wrong password.

**Old Dropbear keeps dropping**: SSH compatibility on Auto or Legacy.

**"Another LuCI change is still waiting for Apply confirmation"**: confirm or revert the change at the top right of LuCI.

**YouTube "Something went wrong"**: keep Block QUIC on Auto.

**OpenClash or PassWall conflict**: not both in TUN mode; set Tomato Tunnel to SOCKS5 only.

**Page looks old after an update**: refresh with Ctrl+Shift+R, or clear the browser cache on a phone.

**Ads still show**: DNS through the tunnel must be Yes and Manage dnsmasq on. Phones with their own Private DNS skip the block.

**Xray with payload: "server answered … not 101"**: turn on Enhanced, or check Bug host, Path and Host header.

## 20. Version history

| Version | Highlights |
|---|---|
| 1.0.0 | SSH client: Payload, TLS/SNI, WebSocket, Enhanced, SlowDNS |
| 1.1.0 | Dashboard, live switch, Manual / Fallback / Auto, ZiVPN |
| 1.2.0 | Usage, Change IP, account expiry, 11 architectures |
| 1.2.1 | New logo |
| 1.3.0 | Xray accounts and add-on, Show on Dashboard, Indonesian IPs direct |
| 1.3.1 | Only the Tomato Tunnel Xray build is used |
| 1.4.0 | Telegram bot |
| 1.5.0 | Old Dropbear fix, faster Xray TUN |
| 1.6.0 | Several modems, IP ranges, Go out through, Balance, new payload tags, banner header |
| 1.7.0 | New look, Connections tab, real ping, Fallback goes back, Block QUIC, Direct domains, Schedule |
| 1.7.1 | Tunnel on/off schedule, faster DNS, no more late notifications, Balance by weight, save fix on OpenWrt 24.10 |
| 1.7.2 | One Xray process for Balance, YouTube fix, Schedule "until", Tailscale through the tunnel, Usage "Show all", phone layout fixes |
| 1.7.3 | Xray over SlowDNS, Xray payload, SlowDNS records HTTPS/SVCB/DNSKEY/A/AAAA, resolver Auto, EDNS0 and KCP window, Stop no longer hangs |
| 1.7.4 | Start and Save work with a pending LuCI Apply |
| 1.7.5 | Router traffic through the tunnel |
| 1.7.6 | Change IP for HiLink/Orbit |
| 1.7.7 | Faster SlowDNS (UDP sockets, Extra polls) |
| 1.7.8 | Steady SlowDNS speed, A/AAAA no longer stall |
| 1.7.9 | Start on boot waits for WAN, fewer SSH reconnects, smoother Xray, more accurate ADB Change IP |
| 1.8.0 | Lighter and safer on small routers, clean uninstall, faster reconnect, Christmas banner |
| 1.8.1 | Rules (Tunnel, Direct, Block per site, rule-sets from a link or file, Clash import), Rule column in Connections, HiLink Change IP by network scan, SlowDNS UDP sockets default 1 |
| 1.8.2 | Rule-sets download through the tunnel, Upload file for rule-sets, Clash import from a file |
| 1.9.0 | Xray built in (no add-on, about 100 MB less RAM), Zashboard built in (replaces the Connections tab), Site check on the Dashboard, rule-sets use a third of the RAM, safer update, Happy New Year banner |
| 1.9.1 | Proxy groups (Select, Fastest, Fallback, nested groups), Rule / Global / Direct routing, group cards and DIRECT ping in Zashboard, Change IP schedule in minutes, group accounts reconnect faster after Change IP, new Happy New Year banner |
| 1.9.2 | Settings › Rules fits phone screens in every LuCI theme: Routing choices no longer overlap, Groups, Rule list and Rule-sets show as tidy cards with buttons in one row |

---

Made by [@dudulrealnofek](https://t.me/dudulrealnofek). Group: [@tfnuklir](https://t.me/tfnuklir).
