#!/usr/bin/env bash
# Linux host prerequisite. Applies only to the dedicated gateway container's fixed bridge address.
set -euo pipefail
if [[ $# -gt 0 && ( $# -ne 1 || $1 != --validate-network ) ]]; then
    echo 'Usage: enforce-egress.sh [--validate-network]' >&2
    exit 2
fi
# Validate before touching locks/chains. Values are argv to Python, never shell code or iptables syntax.
source_address=$(python3 - "${DG_GATEWAY_DOCKER_ADDRESS:-172.31.84.2}" "${DG_GATEWAY_LOCAL_NET:-172.31.84.0/24}" <<'PY'
import ipaddress
import sys
try:
    address = ipaddress.IPv4Address(sys.argv[1])
    network = ipaddress.IPv4Network(sys.argv[2], strict=True)
    private_ranges = (ipaddress.IPv4Network('10.0.0.0/8'), ipaddress.IPv4Network('172.16.0.0/12'),
                      ipaddress.IPv4Network('192.168.0.0/16'))
    if (str(address) != sys.argv[1] or str(network) != sys.argv[2] or network.prefixlen > 30 or
            not any(network.subnet_of(parent) for parent in private_ranges) or address not in network or
            address in (network.network_address, network.broadcast_address, network.network_address + 1)):
        raise ValueError()
except (ValueError, TypeError):
    print('Invalid DringgPhone private Docker network configuration.', file=sys.stderr)
    raise SystemExit(1)
print(address)
PY
)
if [[ $# -eq 1 ]]; then
    echo 'Validated the private DringgPhone Docker network configuration; no firewall changes.'
    exit 0
fi
[[ $(id -u) == 0 ]] || { echo 'Run on the Linux Docker host as root.' >&2; exit 1; }
command -v iptables >/dev/null
command -v flock >/dev/null
exec 9>/run/lock/dringgphone-firewall.lock
flock -x 9
iptables -nL DOCKER-USER >/dev/null
chain=DGPHONE_EGRESS
host_chain=DGPHONE_HOST
egress_rules() {
    echo '-m conntrack --ctstate ESTABLISHED,RELATED -j RETURN'
    for network in 0.0.0.0/8 10.0.0.0/8 100.64.0.0/10 127.0.0.0/8 169.254.0.0/16 \
        172.16.0.0/12 192.0.0.0/24 192.0.2.0/24 192.88.99.0/24 192.168.0.0/16 \
        198.18.0.0/15 198.51.100.0/24 203.0.113.0/24 224.0.0.0/4 240.0.0.0/4; do
        echo "-d $network -j REJECT --reject-with icmp-port-unreachable"
    done
    echo '-p tcp -m multiport --dports 53,443,5060,5061 -j RETURN'
    echo '-p udp -m udp --dport 53 -j RETURN'
    echo '-p udp -m udp --dport 5060:5061 -j RETURN'
    echo '-p udp -m udp --dport 1024:65535 -j RETURN'
    echo '-j REJECT --reject-with icmp-port-unreachable'
}
host_rules() {
    echo '-m conntrack --ctstate ESTABLISHED,RELATED -j RETURN'
    echo '-j REJECT --reject-with icmp-port-unreachable'
}
verify_chain() {
    local name=$1 generator=$2 actual expected
    actual=$(iptables -S "$name" | sed '/^-N /d; s/--ctstate RELATED,ESTABLISHED/--ctstate ESTABLISHED,RELATED/g')
    expected=$("$generator" | while IFS= read -r rule; do echo "-A $name $rule"; done)
    [[ $actual == "$expected" ]] || {
        echo 'DringgPhone firewall content differs from the required ordered policy; operator review required.' >&2
        exit 1
    }
}
verify_jump() {
    local parent=$1 name=$2 comment=$3 first count
    first=$(iptables -S "$parent" | sed -n '/^-A /{p;q;}')
    count=$(iptables -S "$parent" | awk -v name="$name" '$0 ~ "-j " name "($| )" {n++} END {print n+0}')
    [[ $first == "-A $parent -s $source_address/32 -m comment --comment $comment -j $name" && $count == 1 ]] || {
        echo 'DringgPhone firewall jump order or ownership requires operator review.' >&2
        exit 1
    }
}
verify_policy() {
    verify_chain "$chain" egress_rules
    verify_chain "$host_chain" host_rules
    verify_jump DOCKER-USER "$chain" dringgphone-egress
    verify_jump INPUT "$host_chain" dringgphone-host-isolation
}
if iptables -C DOCKER-USER -s "$source_address" -m comment --comment dringgphone-egress -j "$chain" 2>/dev/null; then
    iptables -C INPUT -s "$source_address" -m comment --comment dringgphone-host-isolation -j "$host_chain" 2>/dev/null || {
        echo 'Partial DringgPhone policy detected; repair host isolation before starting the gateway.' >&2
        exit 1
    }
    verify_policy
    echo 'Verified the installed DringgPhone firewall policy and jump order.'
    exit 0
fi
# Refuse to repurpose an existing chain. There is no flush of shared host firewall rules.
iptables -N "$chain"
iptables -N "$host_chain"
linked=false
cleanup() {
    if [[ $linked == false ]]; then
        iptables -D DOCKER-USER -s "$source_address" -m comment --comment dringgphone-egress -j "$chain" 2>/dev/null || true
        iptables -D INPUT -s "$source_address" -m comment --comment dringgphone-host-isolation -j "$host_chain" 2>/dev/null || true
        iptables -F "$chain" || true
        iptables -X "$chain" || true
        iptables -F "$host_chain" || true
        iptables -X "$host_chain" || true
    fi
}
trap cleanup EXIT
while IFS= read -r rule; do
    read -r -a arguments <<< "$rule"
    iptables -A "$chain" "${arguments[@]}"
done < <(egress_rules)
while IFS= read -r rule; do
    read -r -a arguments <<< "$rule"
    iptables -A "$host_chain" "${arguments[@]}"
done < <(host_rules)
iptables -I DOCKER-USER 1 -s "$source_address" -m comment --comment dringgphone-egress -j "$chain"
iptables -I INPUT 1 -s "$source_address" -m comment --comment dringgphone-host-isolation -j "$host_chain"
verify_policy
linked=true
echo 'Installed the dedicated DringgPhone egress policy. Persist it using the host firewall manager.'
