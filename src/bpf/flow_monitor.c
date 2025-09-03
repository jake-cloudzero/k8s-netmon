#include <linux/bpf.h>
#include <linux/if_ether.h>
#include <linux/ip.h>
#include <linux/ipv6.h>
#include <linux/tcp.h>
#include <linux/udp.h>
#include <linux/in.h>
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_endian.h>

#define MAX_FLOWS 100000
#define MAX_EVENTS 10000

// Flow key - identifies unique network flows
struct flow_key {
    __be32 src_ip;
    __be32 dst_ip;
    __be16 src_port;
    __be16 dst_port;
    __u8   protocol;
    __u8   pad[3];
} __attribute__((packed));

// Flow statistics
struct flow_stats {
    __u64 packets;
    __u64 bytes;
    __u64 first_seen;
    __u64 last_seen;
    __u8  tcp_flags;
    __u8  direction; // 0=ingress, 1=egress
    __u16 pad;
} __attribute__((packed));

// Event sent to userspace
struct flow_event {
    struct flow_key key;
    struct flow_stats stats;
    __u64 timestamp;
    __u32 ifindex;
    __u8  event_type; // 0=new, 1=update, 2=close
    __u8  pad[3];
} __attribute__((packed));

// BPF maps
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, MAX_FLOWS);
    __type(key, struct flow_key);
    __type(value, struct flow_stats);
} flows SEC(".maps");

struct {
    __uint(type, BPF_MAP_TYPE_PERF_EVENT_ARRAY);
    __uint(key_size, sizeof(int));
    __uint(value_size, sizeof(int));
} events SEC(".maps");

// Helper to parse packet and extract flow info
static __always_inline int parse_packet(struct __sk_buff *skb, struct flow_key *key, 
                                       __u16 *payload_len, __u8 *tcp_flags) {
    void *data = (void *)(long)skb->data;
    void *data_end = (void *)(long)skb->data_end;
    
    struct ethhdr *eth = data;
    if ((void *)(eth + 1) > data_end)
        return -1;
    
    if (eth->h_proto != bpf_htons(ETH_P_IP))
        return -1;
    
    struct iphdr *ip = (void *)(eth + 1);
    if ((void *)(ip + 1) > data_end)
        return -1;
    
    key->src_ip = ip->saddr;
    key->dst_ip = ip->daddr;
    key->protocol = ip->protocol;
    *payload_len = bpf_ntohs(ip->tot_len) - (ip->ihl * 4);
    
    if (ip->protocol == IPPROTO_TCP) {
        struct tcphdr *tcp = (void *)ip + (ip->ihl * 4);
        if ((void *)(tcp + 1) > data_end)
            return -1;
        
        key->src_port = tcp->source;
        key->dst_port = tcp->dest;
        *tcp_flags = tcp->fin | (tcp->syn << 1) | (tcp->rst << 2) | 
                     (tcp->psh << 3) | (tcp->ack << 4) | (tcp->urg << 5);
        *payload_len -= tcp->doff * 4;
    } else if (ip->protocol == IPPROTO_UDP) {
        struct udphdr *udp = (void *)ip + (ip->ihl * 4);
        if ((void *)(udp + 1) > data_end)
            return -1;
        
        key->src_port = udp->source;
        key->dst_port = udp->dest;
        *tcp_flags = 0;
        *payload_len = bpf_ntohs(udp->len) - sizeof(struct udphdr);
    } else {
        key->src_port = 0;
        key->dst_port = 0;
        *tcp_flags = 0;
    }
    
    return 0;
}

SEC("tc")
int flow_monitor(struct __sk_buff *skb) {
    struct flow_key key = {};
    struct flow_stats *stats;
    struct flow_event event = {};
    __u16 payload_len = 0;
    __u8 tcp_flags = 0;
    __u64 now = bpf_ktime_get_ns();
    
    // Parse packet
    if (parse_packet(skb, &key, &payload_len, &tcp_flags) < 0)
        return TC_ACT_OK;
    
    // Determine direction based on interface
    __u8 direction = (skb->ingress_ifindex == 0) ? 1 : 0; // 0=ingress, 1=egress
    
    // Look up existing flow
    stats = bpf_map_lookup_elem(&flows, &key);
    
    if (stats) {
        // Update existing flow
        __sync_fetch_and_add(&stats->packets, 1);
        __sync_fetch_and_add(&stats->bytes, skb->len);
        stats->last_seen = now;
        stats->tcp_flags |= tcp_flags;
        
        // Send periodic updates (every 100 packets or 10 seconds)
        if (stats->packets % 100 == 0 || 
            (now - stats->last_seen) > 10000000000ULL) {
            event.key = key;
            event.stats = *stats;
            event.timestamp = now;
            event.ifindex = skb->ifindex;
            event.event_type = 1; // update
            
            bpf_perf_event_output(skb, &events, BPF_F_CURRENT_CPU,
                                  &event, sizeof(event));
        }
    } else {
        // New flow
        struct flow_stats new_stats = {
            .packets = 1,
            .bytes = skb->len,
            .first_seen = now,
            .last_seen = now,
            .tcp_flags = tcp_flags,
            .direction = direction
        };
        
        if (bpf_map_update_elem(&flows, &key, &new_stats, BPF_NOEXIST) == 0) {
            // Send new flow event
            event.key = key;
            event.stats = new_stats;
            event.timestamp = now;
            event.ifindex = skb->ifindex;
            event.event_type = 0; // new
            
            bpf_perf_event_output(skb, &events, BPF_F_CURRENT_CPU,
                                  &event, sizeof(event));
        }
    }
    
    return TC_ACT_OK;
}

// Socket tracking for process correlation
struct sock_key {
    __u32 pid;
    __u32 fd;
};

struct sock_info {
    __be32 src_ip;
    __be32 dst_ip;
    __be16 src_port; 
    __be16 dst_port;
    __u8   protocol;
    __u8   pad[3];
    char   comm[16];
};

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 10000);
    __type(key, struct sock_key);
    __type(value, struct sock_info);
} sockets SEC(".maps");

SEC("kprobe/tcp_v4_connect")
int trace_tcp_connect(struct pt_regs *ctx) {
    struct sock *sk = (struct sock *)PT_REGS_PARM1(ctx);
    struct sockaddr_in *addr = (struct sockaddr_in *)PT_REGS_PARM2(ctx);
    
    __u32 pid = bpf_get_current_pid_tgid() >> 32;
    struct sock_key skey = {.pid = pid, .fd = 0};
    struct sock_info info = {};
    
    // Get process name
    bpf_get_current_comm(&info.comm, sizeof(info.comm));
    
    // Get connection info
    bpf_probe_read(&info.dst_ip, sizeof(info.dst_ip), &addr->sin_addr.s_addr);
    bpf_probe_read(&info.dst_port, sizeof(info.dst_port), &addr->sin_port);
    info.protocol = IPPROTO_TCP;
    
    bpf_map_update_elem(&sockets, &skey, &info, BPF_ANY);
    
    return 0;
}

char _license[] SEC("license") = "GPL";