// SPDX-License-Identifier: GPL-2.0
#include <linux/bpf.h>
#include <linux/if_ether.h>
#include <linux/ip.h>
#include <linux/tcp.h>
#include <linux/udp.h>
#include <linux/in.h>
#include <linux/pkt_cls.h>
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_endian.h>
#include "common.h"

// Map definitions
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __type(key, struct flow_key);
    __type(value, struct flow_stats);
    __uint(max_entries, MAX_MAP_ENTRIES);
} flow_map SEC(".maps");

struct {
    __uint(type, BPF_MAP_TYPE_PERF_EVENT_ARRAY);
    __uint(key_size, sizeof(__u32));
    __uint(value_size, sizeof(__u32));
} events SEC(".maps");

// Helper function to parse packet headers
static __always_inline int parse_ip_header(struct __sk_buff *skb, struct flow_key *key, __u8 direction) {
    void *data_end = (void *)(long)skb->data_end;
    void *data = (void *)(long)skb->data;
    struct ethhdr *eth = data;
    struct iphdr *ip;
    
    // Validate Ethernet header
    if ((void *)(eth + 1) > data_end)
        return -1;
    
    if (eth->h_proto != bpf_htons(ETH_P_IP))
        return -1;
    
    // Parse IP header
    ip = (void *)(eth + 1);
    if ((void *)(ip + 1) > data_end)
        return -1;
    
    // Fill flow key based on direction
    if (direction == 0) { // Ingress
        key->src_ip = ip->saddr;
        key->dst_ip = ip->daddr;
    } else { // Egress
        key->src_ip = ip->daddr;
        key->dst_ip = ip->saddr;
    }
    key->protocol = ip->protocol;
    
    // Parse transport layer
    if (ip->protocol == IPPROTO_TCP) {
        struct tcphdr *tcp = (void *)ip + (ip->ihl * 4);
        if ((void *)(tcp + 1) > data_end)
            return -1;
        
        if (direction == 0) {
            key->src_port = bpf_ntohs(tcp->source);
            key->dst_port = bpf_ntohs(tcp->dest);
        } else {
            key->src_port = bpf_ntohs(tcp->dest);
            key->dst_port = bpf_ntohs(tcp->source);
        }
        return tcp->syn ? TCP_STATE_SYN : 
               tcp->fin ? TCP_STATE_FIN :
               tcp->rst ? TCP_STATE_RESET : 
               TCP_STATE_ESTABLISHED;
    } else if (ip->protocol == IPPROTO_UDP) {
        struct udphdr *udp = (void *)ip + (ip->ihl * 4);
        if ((void *)(udp + 1) > data_end)
            return -1;
        
        if (direction == 0) {
            key->src_port = bpf_ntohs(udp->source);
            key->dst_port = bpf_ntohs(udp->dest);
        } else {
            key->src_port = bpf_ntohs(udp->dest);
            key->dst_port = bpf_ntohs(udp->source);
        }
        return 0;
    }
    
    return 0;
}

// TC classifier program
SEC("tc")
int tc_monitor(struct __sk_buff *skb) {
    struct flow_key key = {};
    struct flow_stats *stats;
    struct flow_event event = {};
    __u64 now = bpf_ktime_get_ns();
    __u32 pkt_len = skb->len;
    int tcp_state = 0;
    
    // Determine direction (0=ingress, 1=egress)
    __u8 direction = skb->ingress_ifindex ? 0 : 1;
    
    // Parse packet headers
    tcp_state = parse_ip_header(skb, &key, direction);
    if (tcp_state < 0)
        return TC_ACT_OK;
    
    // Look up or create flow entry
    stats = bpf_map_lookup_elem(&flow_map, &key);
    if (!stats) {
        // New flow
        struct flow_stats new_stats = {};
        new_stats.first_seen = now;
        new_stats.last_seen = now;
        new_stats.state = tcp_state;
        
        if (direction == 0) {
            new_stats.packets_recv = 1;
            new_stats.bytes_recv = pkt_len;
        } else {
            new_stats.packets_sent = 1;
            new_stats.bytes_sent = pkt_len;
        }
        
        bpf_map_update_elem(&flow_map, &key, &new_stats, BPF_ANY);
        
        // Send new flow event
        event.key = key;
        event.stats = new_stats;
        event.event_type = EVENT_TYPE_NEW;
        event.cpu = bpf_get_smp_processor_id();
        event.timestamp = now;
        
        bpf_perf_event_output(skb, &events, BPF_F_CURRENT_CPU, &event, sizeof(event));
    } else {
        // Update existing flow
        stats->last_seen = now;
        if (tcp_state > 0)
            stats->state = tcp_state;
        
        if (direction == 0) {
            __sync_fetch_and_add(&stats->packets_recv, 1);
            __sync_fetch_and_add(&stats->bytes_recv, pkt_len);
        } else {
            __sync_fetch_and_add(&stats->packets_sent, 1);
            __sync_fetch_and_add(&stats->bytes_sent, pkt_len);
        }
        
        // Send update event periodically (every 100 packets)
        if ((stats->packets_sent + stats->packets_recv) % 100 == 0) {
            event.key = key;
            event.stats = *stats;
            event.event_type = EVENT_TYPE_UPDATE;
            event.cpu = bpf_get_smp_processor_id();
            event.timestamp = now;
            
            bpf_perf_event_output(skb, &events, BPF_F_CURRENT_CPU, &event, sizeof(event));
        }
    }
    
    return TC_ACT_OK;
}

char _license[] SEC("license") = "GPL";