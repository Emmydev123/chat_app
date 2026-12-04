# UDP vs. TCP Protocol Comparison

Two standalone Go programs for comparing UDP and TCP over a real network link:

- `server/` — runs on the remote Linux VM (echoes UDP on port `9000` and TCP on port `9001`).
- `client/` — runs on your local machine (sends numbered messages over UDP and TCP and reports received/lost counts, ordering, total span, and RTT).

---

## 1. Build & Upload Server to Your VM

From PowerShell inside `protocol-compare/`:

```powershell
# Cross-compile for Linux (use GOARCH="arm64" if your VM is ARM)
$env:GOOS="linux"; $env:GOARCH="amd64"; go build -o server-linux ./server
Remove-Item Env:GOOS, Env:GOARCH

# Upload over SSH
scp -i <KEY_PATH> server-linux <USER>@<SERVER_IP>:~/compare-server
```

---

## 2. Start the Server (on the VM)

Make sure inbound **UDP `9000`** and **TCP `9001`** are open in your cloud firewall / NSG (and `ufw` if enabled).

```bash
ssh -i <KEY_PATH> <USER>@<SERVER_IP>
```

On the VM:
```bash
chmod +x ~/compare-server
./compare-server
```

*(Custom ports: `./compare-server -udp 9000 -tcp 9001`)*

---

## 3. Run Baseline Test (on Your PC)

From PowerShell inside `protocol-compare/`:

```powershell
# Both UDP and TCP (100 messages each, 20ms apart)
go run ./client -host  102.37.98.57 -count 100 -interval 20ms

# Single protocol only
go run ./client -host 102.37.98.57 -proto udp -count 100 -interval 20ms
go run ./client -host  102.37.98.57 -proto tcp -count 100 -interval 20ms
```

---

## 4. Run Controlled-Loss Test (No Extra Tools Needed)

### Option A: `iptables` on the VM (recommended — does not affect SSH)

1. **Enable 10% packet loss on the VM** (in a second SSH terminal):
   ```bash
   sudo iptables -A INPUT -p udp --dport 9000 -m statistic --mode random --probability 0.10 -j DROP
   sudo iptables -A INPUT -p tcp --dport 9001 -m statistic --mode random --probability 0.10 -j DROP
   ```
   *(Change `0.10` to `0.05` or `0.20` for 5% or 20% loss.)*

2. **Run the client from your PC:**
   ```powershell
   go run ./client -host <SERVER_IP> -count 100 -interval 20ms -timeout 5s
   ```

3. **Remove the loss rules on the VM when done:**
   ```bash
   sudo iptables -D INPUT -p udp --dport 9000 -m statistic --mode random --probability 0.10 -j DROP
   sudo iptables -D INPUT -p tcp --dport 9001 -m statistic --mode random --probability 0.10 -j DROP
   ```

### Option B: `tc netem` on the VM (supports artificial delay & reordering)

Check your network interface name first (`ip route | grep default`, usually `eth0`):

```bash
# Safety auto-reset after 3 minutes
(sleep 180 && sudo tc qdisc del dev eth0 root) &

# Enable 10% loss (optionally add: delay 20ms)
sudo tc qdisc add dev eth0 root netem loss 10%
```

Run the client command from your PC, then clear the rule on the VM:
```bash
sudo tc qdisc del dev eth0 root
```
