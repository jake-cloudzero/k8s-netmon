#!/bin/bash

echo "=== REAL-WORLD FLOW DATA FROM KIND CLUSTER ==="
echo
echo "Timestamp: $(date)"
echo

# Node 1 flows
echo "=== NODE: netmon-test-worker ==="
curl -s http://localhost:8082/api/snapshot 2>/dev/null | jq -r '
  "Node: " + .node_info.name + " (IP: " + .node_info.ip + ")",
  "Total Flows: " + (.summary.total_flows | tostring),
  "",
  "Top 5 flows by bytes:",
  (.sample_flows | sort_by(-.bytes) | .[0:5] | .[] | 
    "  " + .src_ip + ":" + (.src_port|tostring) + " → " + .dst_ip + ":" + (.dst_port|tostring) + 
    " | " + .protocol + " | " + (.bytes|tostring) + " bytes | " + .pod_name + " | node: " + .node_name),
  "",
  "External Traffic:",
  (.external_traffic | .[] | 
    "  " + .src_ip + " → " + .dst_ip + ":" + (.dst_port|tostring) + 
    " | " + .protocol + " | " + (.packets|tostring) + " packets | pod: " + .pod_name)
'

echo
echo "=== NODE: netmon-test-worker2 ==="
curl -s http://localhost:8083/api/snapshot 2>/dev/null | jq -r '
  "Node: " + .node_info.name + " (IP: " + .node_info.ip + ")",
  "Total Flows: " + (.summary.total_flows | tostring),
  "",
  "Top 5 flows by bytes:",
  (.sample_flows | sort_by(-.bytes) | .[0:5] | .[] | 
    "  " + .src_ip + ":" + (.src_port|tostring) + " → " + .dst_ip + ":" + (.dst_port|tostring) + 
    " | " + .protocol + " | " + (.bytes|tostring) + " bytes | " + .pod_name + " | node: " + .node_name),
  "",
  "External Traffic:",
  (.external_traffic | .[] | 
    "  " + .src_ip + " → " + .dst_ip + ":" + (.dst_port|tostring) + 
    " | " + .protocol + " | " + (.packets|tostring) + " packets | pod: " + .pod_name)
'

echo
echo "=== CROSS-NODE COMMUNICATION ==="
# Get flows from both nodes and find cross-node traffic
(curl -s http://localhost:8082/api/flows 2>/dev/null | jq -r '.flows[] | select(.dst_ip | startswith("10.244.2"))' | head -3) | jq -s '.' | jq -r '.[] | "  Worker1→Worker2: " + .src_ip + " → " + .dst_ip + " | " + .protocol + " | " + (.bytes|tostring) + " bytes"' 2>/dev/null || echo "  No cross-node traffic captured yet"

echo
echo "=== REAL KUBERNETES SERVICES ==="
curl -s http://localhost:8082/api/flows 2>/dev/null | jq -r '
  .flows | 
  group_by(.service_name) | 
  map({service: .[0].service_name, count: length, total_bytes: map(.bytes) | add}) |
  sort_by(-.total_bytes) |
  .[] |
  select(.service != "") |
  "  Service: " + .service + " | Flows: " + (.count|tostring) + " | Total: " + (.total_bytes|tostring) + " bytes"
' | head -5

echo
echo "=== PERFORMANCE METRICS ==="
curl -s http://localhost:9090/metrics 2>/dev/null | grep -E "netmon_active_flows|netmon_flows_total|netmon_node_info" | grep -v "^#" | head -10