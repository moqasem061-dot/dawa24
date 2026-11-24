# Download a pgAdmin backup to your PC

pgAdmin saves backups **inside its own container** on the server. Downloading a
big file through pgAdmin's Storage Manager times out ("Connection to pgAdmin
server has been lost"), so we copy it out and download it with `scp`.

Server: `root@srv1986270.hstgr.cloud`

---

## Step 1: Make the backup in pgAdmin

1. Right-click the database → **Backup...**
2. **Filename:** a simple name with no spaces, e.g. `dawa24-20261124.backup`
3. **Format:** `Custom`
4. Click **Backup** and wait for the "Backup completed" message.

---

## Step 2: Copy it out of pgAdmin (on the server)

Open a terminal on your PC and log in to the server:

```bash
ssh root@srv1986270.hstgr.cloud
```

Paste this line, with **your file name** at the start:

```bash
NAME=dawa24-20261124.backup; C=$(docker ps --format '{{.Names}}' | grep -i pgadmin | head -1); F=$(docker exec "$C" find /var/lib/pgadmin/storage -type f -name "$NAME" | head -1); if [ -z "$F" ]; then echo "FILE NOT FOUND: $NAME"; else mkdir -p /root/dl && docker cp "$C:$F" /root/dl/ && ls -lh /root/dl/; fi
```

It finds the pgAdmin container, finds your file, and copies it to `/root/dl/`.
You should see your file in the list at the end. Then leave the server:

```bash
exit
```

---

## Step 3: Download it (on your PC)

Paste this into PowerShell, with your file name:

```powershell
scp -F none root@srv1986270.hstgr.cloud:/root/dl/dawa24-20261124.backup $HOME\Downloads\
```

The file lands in your **Downloads** folder. A few GB takes a while; leave the
window open until the progress reaches 100%.

---

## Step 4: Delete the server copy

Backups are big and fill the server's disk. Once the download is done:

```powershell
ssh -F none root@srv1986270.hstgr.cloud "rm /root/dl/dawa24-20261124.backup"
```

---

## If something goes wrong

| You see | Do this |
|---|---|
| `Permission denied` | You need the server's root password, or your SSH key added to the server. Ask the VPS owner. |
| `Bad owner or permissions on ...\.ssh\config` | You left out `-F none`. Add it right after `scp` or `ssh`. |
| `FILE NOT FOUND` in step 2 | The file name in `NAME=` doesn't match what you typed in pgAdmin. Check spelling, then run the line again. |
| `No such container` or a blank name | pgAdmin isn't running. Check with `docker ps`. |
| The download stops halfway | Run the same `scp` command again. |
