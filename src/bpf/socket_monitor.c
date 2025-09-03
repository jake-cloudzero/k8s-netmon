// SPDX-License-Identifier: GPL-2.0
#include <linux/bpf.h>
#include <linux/types.h>
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>
#include "common.h"

// Socket state tracking map
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __type(key, __u64);  // Socket cookie
    __type(value, struct flow_key);
    __uint(max_entries, MAX_MAP_ENTRIES);
} socket_map SEC(".maps");

// Shared flow map (same as in tc_monitor.c)
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __type(key, struct flow_key);
    __type(value, struct flow_stats);
    __uint(max_entries, MAX_MAP_ENTRIES);
    __uint(pinning, LIBBPF_PIN_BY_NAME);
} flow_map SEC(".maps");

// Events map
struct {
    __uint(type, BPF_MAP_TYPE_PERF_EVENT_ARRAY);
    __uint(key_size, sizeof(__u32));
    __uint(value_size, sizeof(__u32));
    __uint(pinning, LIBBPF_PIN_BY_NAME);
} events SEC(".maps");

// Track TCP connect events
SEC("kprobe/tcp_v4_connect")
int trace_tcp_connect_entry(struct pt_regs *ctx) {
    struct sock *sk = (struct sock *)PT_REGS_PARM1(ctx);
    struct flow_key key = {};
    struct flow_stats stats = {};
    struct flow_event event = {};
    __u64 sock_cookie;
    __u64 now = bpf_ktime_get_ns();
    
    // Get socket cookie for tracking
    sock_cookie = bpf_get_socket_cookie(sk);
    
    // Extract connection info
    bpf_probe_read_kernel(&key.src_ip, sizeof(key.src_ip), &sk->__sk_common.skc_rcv_saddr);
    bpf_probe_read_kernel(&key.dst_ip, sizeof(key.dst_ip), &sk->__sk_common.skc_daddr);
    bpf_probe_read_kernel(&key.src_port, sizeof(key.src_port), &sk->__sk_common.skc_num);
    bpf_probe_read_kernel(&key.dst_port, sizeof(key.dst_port), &sk->__sk_common.skc_dport);
    
    // Convert port to host byte order
    key.dst_port = bpf_ntohs(key.dst_port);
    key.protocol = IPPROTO_TCP;
    
    // Store socket mapping
    bpf_map_update_elem(&socket_map, &sock_cookie, &key, BPF_ANY);
    
    // Initialize flow stats
    stats.first_seen = now;
    stats.last_seen = now;
    stats.state = TCP_STATE_SYN;
    
    // Update flow map
    bpf_map_update_elem(&flow_map, &key, &stats, BPF_NOEXIST);
    
    // Send new connection event
    event.key = key;
    event.stats = stats;
    event.event_type = EVENT_TYPE_NEW;
    event.cpu = bpf_get_smp_processor_id();
    event.timestamp = now;
    
    bpf_perf_event_output(ctx, &events, BPF_F_CURRENT_CPU, &event, sizeof(event));
    
    return 0;
}

// Track TCP close events
SEC("kprobe/tcp_close")
int trace_tcp_close(struct pt_regs *ctx) {
    struct sock *sk = (struct sock *)PT_REGS_PARM1(ctx);
    struct flow_key *key;
    struct flow_stats *stats;
    struct flow_event event = {};
    __u64 sock_cookie;
    __u64 now = bpf_ktime_get_ns();
    
    // Get socket cookie
    sock_cookie = bpf_get_socket_cookie(sk);
    
    // Look up flow key from socket map
    key = bpf_map_lookup_elem(&socket_map, &sock_cookie);
    if (!key)
        return 0;
    
    // Look up flow stats
    stats = bpf_map_lookup_elem(&flow_map, key);
    if (stats) {
        stats->last_seen = now;
        stats->state = TCP_STATE_FIN;
        
        // Send destroy event
        event.key = *key;
        event.stats = *stats;
        event.event_type = EVENT_TYPE_DESTROY;
        event.cpu = bpf_get_smp_processor_id();
        event.timestamp = now;
        
        bpf_perf_event_output(ctx, &events, BPF_F_CURRENT_CPU, &event, sizeof(event));
    }
    
    // Clean up socket mapping
    bpf_map_delete_elem(&socket_map, &sock_cookie);
    
    return 0;
}

// Track UDP sendmsg
SEC("kprobe/udp_sendmsg")
int trace_udp_sendmsg(struct pt_regs *ctx) {
    struct sock *sk = (struct sock *)PT_REGS_PARM1(ctx);
    struct msghdr *msg = (struct msghdr *)PT_REGS_PARM2(ctx);
    size_t len = (size_t)PT_REGS_PARM3(ctx);
    
    struct flow_key key = {};
    struct flow_stats *stats;
    __u64 now = bpf_ktime_get_ns();
    
    // Extract connection info
    bpf_probe_read_kernel(&key.src_ip, sizeof(key.src_ip), &sk->__sk_common.skc_rcv_saddr);
    bpf_probe_read_kernel(&key.src_port, sizeof(key.src_port), &sk->__sk_common.skc_num);
    key.protocol = IPPROTO_UDP;
    
    // Get destination from msghdr
    struct sockaddr_in *sin;
    bpf_probe_read_kernel(&sin, sizeof(sin), &msg->msg_name);
    if (sin) {
        bpf_probe_read_kernel(&key.dst_ip, sizeof(key.dst_ip), &sin->sin_addr.s_addr);
        bpf_probe_read_kernel(&key.dst_port, sizeof(key.dst_port), &sin->sin_port);
        key.dst_port = bpf_ntohs(key.dst_port);
    }
    
    // Update flow stats
    stats = bpf_map_lookup_elem(&flow_map, &key);
    if (!stats) {
        struct flow_stats new_stats = {};
        new_stats.first_seen = now;
        new_stats.last_seen = now;
        new_stats.packets_sent = 1;
        new_stats.bytes_sent = len;
        
        bpf_map_update_elem(&flow_map, &key, &new_stats, BPF_ANY);
    } else {
        __sync_fetch_and_add(&stats->packets_sent, 1);
        __sync_fetch_and_add(&stats->bytes_sent, len);
        stats->last_seen = now;
    }
    
    return 0;
}

char _license[] SEC("license") = "GPL";