#!/bin/sh

TABLE=1080
PREF_MAIN=1070
PREF_BYPASS=1075
PREF_TUN=1080
PREF_SELF=1081
PREF_TS=1072
TSMARK=0x80000/0xff0000
STATE=/etc/tomato-tunnel
IDLIST=/usr/share/tomato-tunnel/cidr-id.txt
IDMARK=0x7454
SELFMARK=0x7455
SELFGID=65534
DNSBAK=$STATE/dnsmasq.bak

TUN=${TUN:-tt0}
[ -n "$LAN" ] || LAN=$(uci -q get tomato-tunnel.main.lan_iface)
LAN=${LAN:-br-lan}

# One net.sh at a time. The daemon, the init script (stop, boot) and the
# package scripts can all call "down"; run back to back they are harmless,
# run on top of each other they raced on the dnsmasq backup. The wait is
# bounded so a stuck holder can never block the caller for good.
if command -v flock >/dev/null 2>&1; then
	mkdir -p /var/lock
	exec 8>/var/lock/tomato-tunnel-net.lock
	i=0
	# BusyBox flock has no -w: poll flock -n, at most 60 s.
	while ! flock -n 8; do
		[ $i -lt 60 ] || { echo "net.sh: lock busy for 60 s, going ahead" >&2; break; }
		sleep 1
		i=$((i + 1))
	done
fi

have_nft() { command -v nft >/dev/null 2>&1 && nft list tables >/dev/null 2>&1; }
log() { echo "$*"; }

private4="0.0.0.0/8 10.0.0.0/8 100.64.0.0/10 127.0.0.0/8 169.254.0.0/16 172.16.0.0/12 192.168.0.0/16 224.0.0.0/4 240.0.0.0/4"

is_v6() { case "$1" in *:*) return 0;; esac; return 1; }

rules_del() {
	for fam in -4 -6; do
		for p in $PREF_MAIN $PREF_TS $PREF_BYPASS $PREF_TUN $PREF_SELF; do
			while ip $fam rule del pref $p 2>/dev/null; do :; done
		done
		ip $fam route flush table $TABLE 2>/dev/null
	done
}

tun_routes() {
	ip -4 route replace default dev "$TUN" table $TABLE || return 1
	ip -6 route replace default dev "$TUN" table $TABLE 2>/dev/null
	return 0
}

tun_up() {
	rules_del
	tun_routes || { log "tun: $TUN missing"; return 1; }
	for fam in -4 -6; do
		ip $fam rule add pref $PREF_MAIN lookup main suppress_prefixlength 0 2>/dev/null
		ip $fam rule add pref $PREF_TUN iif "$LAN" lookup $TABLE 2>/dev/null
	done
	for b in $BYPASS; do
		if is_v6 "$b"; then f=-6; else f=-4; fi
		ip $f rule add pref $PREF_BYPASS from "$b" lookup main 2>/dev/null
		ip $f rule add pref $PREF_BYPASS to "$b" lookup main 2>/dev/null
	done
	ts_up
	byp_id_up
	self_up
	fw_allow
	acct_up
	if ! fw4_forward && command -v iptables >/dev/null 2>&1; then
		iptables -C FORWARD -i "$LAN" -o "$TUN" -j ACCEPT 2>/dev/null || iptables -I FORWARD -i "$LAN" -o "$TUN" -j ACCEPT
		iptables -C FORWARD -i "$TUN" -o "$LAN" -j ACCEPT 2>/dev/null || iptables -I FORWARD -i "$TUN" -o "$LAN" -j ACCEPT
	fi
	log "LAN ($LAN) routed through $TUN, table $TABLE"
}

ts_up() {
	[ -x /usr/sbin/tailscaled ] || return 0
	for fam in -4 -6; do
		ip $fam rule add pref $PREF_TS lookup 52 suppress_prefixlength 0 2>/dev/null
	done
	case "$(uci -q get tomato-tunnel.main.tailscale)" in
	0|off) log "Tailscale goes direct, tailnet reachable from LAN"; return 0 ;;
	esac
	for fam in -4 -6; do
		ip $fam rule add pref $PREF_TS fwmark $TSMARK lookup $TABLE 2>/dev/null
		ip $fam rule add pref $PREF_TS iif tailscale0 lookup $TABLE 2>/dev/null
	done
	log "Tailscale goes through the tunnel"
}

fw4_forward() { have_nft && nft list chain inet fw4 forward >/dev/null 2>&1; }

fw_allow() {
	fw4_forward || return 0
	nft list chain inet fw4 forward | grep -q tomato-tunnel-rt && return 0
	nft insert rule inet fw4 forward iifname "$TUN" counter accept comment "tomato-tunnel-rt"
	nft insert rule inet fw4 forward oifname "$TUN" counter accept comment "tomato-tunnel-rt"
}

acct_up() {
	have_nft || return 0
	nft delete table inet tomato_tunnel_acct 2>/dev/null
	nft -f - <<NFT 2>/dev/null || log "per-device usage not available (nftables)"
table inet tomato_tunnel_acct {
	set lan_up { type ipv4_addr; size 4096; flags dynamic; }
	set lan_dn { type ipv4_addr; size 4096; flags dynamic; }
	chain count {
		type filter hook forward priority filter - 5; policy accept;
		iifname "$LAN" oifname "$TUN" update @lan_up { ip saddr counter }
		iifname "$TUN" oifname "$LAN" update @lan_dn { ip daddr counter }
	}
}
NFT
}

id_elements() {
	tr '\n' ',' < "$IDLIST" | sed 's/,*$//; s/,/, /g'
}

byp_id_up() {
	have_nft && nft delete table inet tomato_tunnel_byp 2>/dev/null
	[ "$BYPASS_ID" = 1 ] || return 0
	[ -s "$IDLIST" ] || { log "Indonesian IP list missing"; return 0; }
	have_nft || { log "Indonesian IPs direct needs nftables"; return 0; }
	nft -f - <<NFT || { log "Indonesian IPs direct: nft failed"; return 0; }
table inet tomato_tunnel_byp {
	set id4 { type ipv4_addr; flags interval; auto-merge; elements = { $(id_elements) } }
	chain pre {
		type filter hook prerouting priority mangle - 5; policy accept;
		iifname "$LAN" ip daddr @id4 meta mark set $IDMARK
	}
	chain out {
		type route hook output priority mangle - 10; policy accept;
		meta skgid != $SELFGID ip daddr @id4 meta mark set $IDMARK
	}
}
NFT
	ip -4 rule add pref $PREF_BYPASS fwmark $IDMARK lookup main 2>/dev/null
	log "Indonesian IPs go direct ($(wc -l < "$IDLIST") ranges)"
}

# Router-self traffic (speedtest, opkg, curl run on the router) goes through
# the tunnel too, like OpenClash "Router-Self Proxy". Every tomato-tunnel
# process runs with gid $SELFGID (main.go), so the tunnel's own connections to
# the server, the bot and account tests stay direct. DNS and NTP stay as they
# were so the router can always resolve and keep its clock; ping stays
# direct too (the TUN engine does not carry ICMP).
self_up() {
	have_nft && nft delete table inet tomato_tunnel_self 2>/dev/null
	[ "$ROUTER_SELF" = 1 ] || return 0
	have_nft || { log "router traffic through the tunnel needs nftables"; return 0; }
	nft -f - <<NFT || { log "router traffic through the tunnel: nft failed"; return 0; }
table inet tomato_tunnel_self {
	chain out {
		type route hook output priority mangle - 5; policy accept;
		meta skgid $SELFGID return
		meta mark != 0 return
		oifname "lo" return
		fib daddr type { local, broadcast, multicast, anycast } return
		ip daddr { $(echo $private4 | sed 's/ /, /g') } return
		ip6 daddr { ::/127, fe80::/10, fc00::/7, ff00::/8 } return
		meta l4proto { icmp, ipv6-icmp } return
		meta l4proto { tcp, udp } th dport { 53, 123 } return
		meta mark set $SELFMARK
	}
}
NFT
	for fam in -4 -6; do
		ip $fam rule add pref $PREF_SELF fwmark $SELFMARK lookup $TABLE 2>/dev/null
	done
	log "Router traffic goes through the tunnel"
}

self_down() {
	have_nft && nft delete table inet tomato_tunnel_self 2>/dev/null
}

byp_id_down() {
	have_nft && nft delete table inet tomato_tunnel_byp 2>/dev/null
}

acct_down() {
	have_nft && nft delete table inet tomato_tunnel_acct 2>/dev/null
}

fw_revoke() {
	have_nft || return 0
	nft -a list chain inet fw4 forward 2>/dev/null | sed -n 's/.*tomato-tunnel-rt.*# handle \([0-9]*\).*/\1/p' | while read -r h; do
		nft delete rule inet fw4 forward handle "$h"
	done
}

tun_down() {
	self_down
	byp_id_down
	acct_down
	fw_revoke
	rules_del
	if command -v iptables >/dev/null 2>&1; then
		while iptables -D FORWARD -i "$LAN" -o "$TUN" -j ACCEPT 2>/dev/null; do :; done
		while iptables -D FORWARD -i "$TUN" -o "$LAN" -j ACCEPT 2>/dev/null; do :; done
	fi
}

redir_up() {
	redir_down
	local by="" from=""
	for b in $BYPASS; do
		is_v6 "$b" && continue
		by="$by, $b"
		from="$from, $b"
	done
	if have_nft; then
		local set4=$(echo $private4 | sed 's/ /, /g')
		if [ "$BYPASS_ID" = 1 ] && [ -s "$IDLIST" ]; then
			set4="$set4, $(id_elements)"
			log "Indonesian IPs go direct"
		fi
		nft -f - <<NFT || return 1
table ip tomato_tunnel {
	set skip_to { type ipv4_addr; flags interval; auto-merge; elements = { $set4$by } }
	set skip_from { type ipv4_addr; flags interval; auto-merge; elements = { 255.255.255.255$from } }
	chain pre {
		type nat hook prerouting priority dstnat - 5; policy accept;
		iifname "$LAN" ip daddr @skip_to return
		iifname "$LAN" ip saddr @skip_from return
		iifname "$LAN" meta l4proto tcp redirect to :$REDIR_PORT
	}
$( [ "$ROUTER_SELF" = 1 ] && cat <<OUT
	chain out {
		type nat hook output priority -105; policy accept;
		meta skgid $SELFGID return
		oifname "lo" return
		ip daddr @skip_to return
		fib daddr type local return
		meta l4proto tcp redirect to :$REDIR_PORT
	}
OUT
)
}
NFT
	else
		iptables -t nat -N TOMATO_TUNNEL 2>/dev/null
		for n in $private4 $(echo "$by" | tr ',' ' '); do
			iptables -t nat -A TOMATO_TUNNEL -d "$n" -j RETURN
		done
		for n in $(echo "$from" | tr ',' ' '); do
			iptables -t nat -A TOMATO_TUNNEL -s "$n" -j RETURN
		done
		iptables -t nat -A TOMATO_TUNNEL -p tcp -j REDIRECT --to-ports "$REDIR_PORT"
		iptables -t nat -I PREROUTING -i "$LAN" -p tcp -j TOMATO_TUNNEL
	fi
	log "LAN TCP redirected to port $REDIR_PORT"
}

redir_down() {
	have_nft && nft delete table ip tomato_tunnel 2>/dev/null
	if command -v iptables >/dev/null 2>&1; then
		while iptables -t nat -D PREROUTING -i "$LAN" -p tcp -j TOMATO_TUNNEL 2>/dev/null; do :; done
		iptables -t nat -F TOMATO_TUNNEL 2>/dev/null
		iptables -t nat -X TOMATO_TUNNEL 2>/dev/null
	fi
}

dns_up() {
	[ "$DNS_MODE" = tunnel ] && [ "$MANAGE_DNSMASQ" = 1 ] || return 0
	mkdir -p "$STATE"
	if [ ! -f "$DNSBAK" ]; then
		{
			echo "noresolv=$(uci -q get dhcp.@dnsmasq[0].noresolv)"
			echo "server=$(uci -q get dhcp.@dnsmasq[0].server)"
			echo "addmac=$(uci -q get dhcp.@dnsmasq[0].addmac)"
		} > "$DNSBAK"
	fi
	uci -q batch <<UCI
set dhcp.@dnsmasq[0].noresolv='1'
delete dhcp.@dnsmasq[0].server
add_list dhcp.@dnsmasq[0].server='127.0.0.1#$DNS_PORT'
set dhcp.@dnsmasq[0].addmac='1'
commit dhcp
UCI
	/etc/init.d/dnsmasq restart >/dev/null 2>&1
	log "dnsmasq uses 127.0.0.1#$DNS_PORT"
}

dns_down() {
	[ -f "$DNSBAK" ] || return 0
	local nr srv s cur am
	nr=$(sed -n 's/^noresolv=//p' "$DNSBAK")
	am=$(sed -n 's/^addmac=//p' "$DNSBAK")
	srv=$(sed -n 's/^server=//p' "$DNSBAK")
	rm -f "$DNSBAK"
	cur=" $(uci -q get dhcp.@dnsmasq[0].server) "
	case "$cur" in
		*" 127.0.0.1#"*) ;;
		*)
			# Our redirect is no longer there: someone changed the DNS
			# settings while the tunnel ran. Keep their settings.
			log "dnsmasq settings were changed meanwhile, left as they are"
			return 0
			;;
	esac
	uci -q delete dhcp.@dnsmasq[0].server
	for s in $srv; do uci -q add_list dhcp.@dnsmasq[0].server="$s"; done
	if [ -n "$nr" ]; then uci -q set dhcp.@dnsmasq[0].noresolv="$nr"; else uci -q delete dhcp.@dnsmasq[0].noresolv; fi
	if [ -n "$am" ]; then uci -q set dhcp.@dnsmasq[0].addmac="$am"; else uci -q delete dhcp.@dnsmasq[0].addmac; fi
	uci -q commit dhcp
	/etc/init.d/dnsmasq restart >/dev/null 2>&1
	log "dnsmasq restored"
}

case "$1" in
	up)
		case "$NET_MODE" in
			tun) tun_up || exit 1 ;;
			redirect) redir_up || exit 1 ;;
		esac
		dns_up
		;;
	routes)
		tun_routes
		;;
	down)
		for p in $(pidof hev-socks5-tunnel); do
			grep -q tomato-tunnel "/proc/$p/cmdline" 2>/dev/null && kill "$p"
		done
		tun_down
		redir_down
		dns_down
		;;
	*)
		echo "usage: $0 up|routes|down" >&2
		exit 2
		;;
esac
exit 0
