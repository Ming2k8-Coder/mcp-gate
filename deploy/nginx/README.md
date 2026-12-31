# Nginx Reverse-Proxy Template

Production template for fronting `swarm-gate` over HTTPS with unbuffered SSE/MCP streaming (`/sse`, `/messages`, `/api/swarm/stream`, and `/mcp`).

## Quick Setup

1. Copy `mcp-gate.conf` to `/etc/nginx/sites-available/mcp-gate.conf` and symlink it into `/etc/nginx/sites-enabled/`.
2. Replace `mcp.example.com` with your domain and adjust `upstream swarm_gate_backend` if `swarm-gate` does not listen on `127.0.0.1:8080`.
3. Provision Let's Encrypt certificates (for example with `certbot certonly --webroot -w /var/www/certbot -d mcp.example.com`).

## Validate Configuration

Test syntax and certificate paths before reloading:

```bash
sudo nginx -t
sudo systemctl reload nginx
```

Verify SSE streams are delivered without buffering:

```bash
curl -N -H "Accept: text/event-stream" https://mcp.example.com/api/swarm/stream
```
