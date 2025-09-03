#!/bin/bash

echo "=== COMPREHENSIVE FLOW DATA ANALYSIS ==="
echo "File: example_flow_data.json"
echo "Generated: $(date)"
echo

# Basic statistics
TOTAL_FLOWS=$(jq 'length' example_flow_data.json)
INTERNAL_FLOWS=$(jq '[.[] | select(.dst_ip | startswith("10."))] | length' example_flow_data.json)
EXTERNAL_FLOWS=$(jq '[.[] | select(.dst_ip | startswith("10.") | not)] | length' example_flow_data.json)
TOTAL_BYTES=$(jq '[.[] | .bytes] | add' example_flow_data.json)
TOTAL_PACKETS=$(jq '[.[] | .packets] | add' example_flow_data.json)

echo "=== OVERALL STATISTICS ==="
echo "Total Flows: $TOTAL_FLOWS"
echo "Internal Flows: $INTERNAL_FLOWS"
echo "External Flows: $EXTERNAL_FLOWS"
echo "Total Bytes: $(echo $TOTAL_BYTES | numfmt --to=iec-i --suffix=B)"
echo "Total Packets: $(echo $TOTAL_PACKETS | numfmt --grouping)"
echo

echo "=== TRAFFIC BY NODE ==="
jq -r 'group_by(.node_name) | .[] | 
  {
    node: .[0].node_name,
    flows: length,
    bytes: (map(.bytes) | add),
    packets: (map(.packets) | add)
  } | 
  "Node: " + .node + " | Flows: " + (.flows|tostring) + " | Bytes: " + (.bytes|tostring) + " | Packets: " + (.packets|tostring)' example_flow_data.json

echo
echo "=== TRAFFIC BY PROTOCOL ==="
jq -r 'group_by(.protocol) | .[] | 
  {
    protocol: .[0].protocol,
    count: length,
    bytes: (map(.bytes) | add)
  } | 
  .protocol + ": " + (.count|tostring) + " flows, " + (.bytes|tostring) + " bytes"' example_flow_data.json

echo
echo "=== TOP 10 FLOWS BY BYTES ==="
jq -r 'sort_by(-.bytes) | .[0:10] | .[] | 
  .src_ip + ":" + (.src_port|tostring) + " → " + .dst_ip + ":" + (.dst_port|tostring) + 
  " | " + .protocol + " | " + (.bytes|tostring) + " bytes | " + .pod_name + " | node: " + .node_name' example_flow_data.json

echo
echo "=== EXTERNAL TRAFFIC BREAKDOWN ==="
jq -r '[.[] | select(.dst_ip | startswith("10.") | not)] | 
  group_by(.dst_ip) | .[] | 
  {
    dest: .[0].dst_ip,
    count: length,
    bytes: (map(.bytes) | add),
    service: (
      if .[0].dst_ip == "8.8.8.8" then "Google DNS"
      elif .[0].dst_ip == "1.1.1.1" then "Cloudflare DNS"
      elif .[0].dst_ip == "142.250.185.78" then "google.com"
      elif .[0].dst_ip == "52.84.228.25" then "aws.amazon.com"
      elif .[0].dst_ip == "140.82.112.3" then "github.com"
      else "Unknown"
      end
    )
  } | 
  .service + " (" + .dest + "): " + (.count|tostring) + " flows, " + (.bytes|tostring) + " bytes"' example_flow_data.json

echo
echo "=== CROSS-NODE COMMUNICATION ==="
jq -r '[.[] | select(.src_ip | split(".")[2]) | select(.dst_ip | split(".")[2]) | 
  select((.src_ip | split(".")[2]) != (.dst_ip | split(".")[2]))] | 
  .[0:5] | .[] |
  "Worker" + (.src_ip | split(".")[2]) + " → Worker" + (.dst_ip | split(".")[2]) + 
  ": " + .src_ip + " → " + .dst_ip + " | " + (.bytes|tostring) + " bytes"' example_flow_data.json 2>/dev/null || echo "No cross-node traffic captured"

echo
echo "=== SERVICE BREAKDOWN ==="
jq -r 'group_by(.service_name) | .[] | 
  select(.[0].service_name != "") |
  {
    service: .[0].service_name,
    count: length,
    bytes: (map(.bytes) | add)
  } | 
  .service + ": " + (.count|tostring) + " flows, " + (.bytes|tostring) + " bytes"' example_flow_data.json | sort -k3 -nr

echo
echo "=== NAMESPACE DISTRIBUTION ==="
jq -r 'group_by(.namespace) | .[] | 
  {
    namespace: .[0].namespace,
    count: length
  } | 
  .namespace + ": " + (.count|tostring) + " flows"' example_flow_data.json