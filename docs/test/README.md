# Testing Falcon Tunnel

| Guide | Where the parts run | What it shows |
|---|---|---|
| [On one machine](local.md) | Everything on your computer | It works, and what the web page looks like |
| [With a virtual machine](vm.md) | Server on a VM, client on your computer | It works across a network |
| [With a VPS](vps.md) | Server on a rented server, client on your computer | It works over the internet |

Do them in this order. Each one adds something the one before cannot show.

For the automated tests (`make check`, `make e2e`), see
[development](../project/development.md).

## The parts

```
FTP program ──► falcon client ══ TLS ══► falcon server ──► FTP server
(your computer)                           (the other side)
```

| Port | What | Reachable from |
|---|---|---|
| 2121 | Falcon client; your FTP program connects here | your computer only |
| 18080 | Falcon server | wherever clients are |
| 12121 | test FTP server | the server machine only |
| 9090 | web page | the server machine only |

## Test passwords

| Used for | User | Password |
|---|---|---|
| The tunnel | | `tunnel123` |
| The web page | `admin` | `admin123` |
| The FTP server | `test` | `test` |

They are fine on your own computer or a private VM. **On a VPS choose your own.**
