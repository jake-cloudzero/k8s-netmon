// SPDX-License-Identifier: GPL-2.0
#ifndef __COMMON_H
#define __COMMON_H

#include <linux/types.h>

#define MAX_MAP_ENTRIES 100000
#define MAX_CPUS 256

// Connection tuple for flow tracking
struct flow_key {
    __u32 src_ip;
    __u32 dst_ip;
    __u16 src_port;
    __u16 dst_port;
    __u8  protocol;
    __u8  pad[3];
} __attribute__((packed));

// Connection statistics
struct flow_stats {
    __u64 packets_sent;
    __u64 packets_recv;
    __u64 bytes_sent;
    __u64 bytes_recv;
    __u64 first_seen;
    __u64 last_seen;
    __u32 tcp_flags;
    __u8  state;
    __u8  pad[3];
} __attribute__((packed));

// Event structure for userspace
struct flow_event {
    struct flow_key key;
    struct flow_stats stats;
    __u32 event_type; // NEW, UPDATE, DESTROY
    __u32 cpu;
    __u64 timestamp;
} __attribute__((packed));

// Event types
enum event_type {
    EVENT_TYPE_NEW = 1,
    EVENT_TYPE_UPDATE = 2,
    EVENT_TYPE_DESTROY = 3,
};

// TCP states
enum tcp_state {
    TCP_STATE_SYN = 1,
    TCP_STATE_ESTABLISHED = 2,
    TCP_STATE_FIN = 3,
    TCP_STATE_RESET = 4,
};

// Helper macros
#define IPPROTO_TCP 6
#define IPPROTO_UDP 17
#define IPPROTO_ICMP 1

#define ETH_P_IP 0x0800

// TCP flags
#define TCP_FIN  0x01
#define TCP_SYN  0x02
#define TCP_RST  0x04
#define TCP_PSH  0x08
#define TCP_ACK  0x10
#define TCP_URG  0x20

#endif /* __COMMON_H */