# Production deploy (model VM)

Everything runs on the Oracle VM next to the model:

| Part | Listens on | How it runs |
| --- | --- | --- |
| Caddy (HTTPS) | 0.0.0.0:80, :443 | `deploy/compose.prod.yml` |
| Next.js web app | 127.0.0.1:3000 | same |
| Go API + workers | 127.0.0.1:8090 | same |
| PostgreSQL | 127.0.0.1:5432 | same (data in the `orcha_pgdata` volume) |
| Model (llama-server) | 127.0.0.1:8080 | systemd `minillm.service` |

Only 22, 80 and 443 are open, in both the OCI security list and the VM's
iptables (`/etc/iptables/rules.v4`). fail2ban guards SSH.

## First setup

1. DNS: an A record for the domain pointing at the VM's public IP.
2. OCI console: ingress rules for TCP 80 and 443 from 0.0.0.0/0.
3. On the VM, in `~/orcha/deploy/`, create `.env` (chmod 600):

   ```
   DOMAIN=example.com
   POSTGRES_PASSWORD=<openssl rand -hex 24>
   ENCRYPTION_KEY=<openssl rand -base64 32>
   AI_PROVIDER=openai
   AI_BASE_URL=http://127.0.0.1:8080
   AI_MODEL=orcha
   AI_STREAMING=true
   AI_CONTEXT_TOKENS=2048
   AI_MAX_OUTPUT_TOKENS=120
   AI_TEMPERATURE=0.5
   AI_PROMPT_STYLE=compact
   MEMORY_EXTRACTION=false
   ```

   **Back up `ENCRYPTION_KEY` off the VM.** Without it every stored message
   and memory is unreadable.
4. `docker compose -f compose.prod.yml up -d --build`

## Invite codes

Sign-up needs an invite code in production (`SIGNUP_INVITE_ONLY`, on by
default). Codes live in the `invite_codes` table; manage them with the server
binary inside the backend container:

```
cd ~/orcha/deploy
B="sudo docker compose -f compose.prod.yml exec backend /server invites"
$B add -note "rahul"                       # random, single use
$B add -code diwali-2026 -uses 50 -days 7  # custom code for an occasion
$B add -verifies-age -note "rahul, 18+"    # also marks them a verified adult
$B list
$B revoke diwali-2026
```

`-verifies-age` means you vouch that this person is an adult (it unlocks the
adult appearance options). Those codes are always random and single-use, so
they can't be guessed or passed around. Give them only to people you know.

## Update

Copy the new commit to `~/orcha` (`git archive HEAD | ssh vm 'tar -x -C ~/orcha'`),
then `docker compose -f compose.prod.yml up -d --build`. Building uses both
CPUs for a few minutes, so replies are slow meanwhile.

## Useful

- Logs: `docker compose -f compose.prod.yml logs -f backend`
- Database shell: `docker compose -f compose.prod.yml exec db psql -U orcha`
- Backup: `docker compose -f compose.prod.yml exec -T db pg_dump -U orcha orcha | gzip > orcha-$(date +%F).sql.gz`
