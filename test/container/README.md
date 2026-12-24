# Linux acceptance in Apple Container

Runs Raymond's native Linux suites in disposable systemd guests on Apple silicon. The host's DNS, resolver configuration and services are never touched, no host administrator access is used, and guests get an internal network without egress plus one read-only staging directory.

```sh
test/container/run.sh image   # once: build the guest image and kernel (needs Docker and Internet access)
test/container/run.sh         # build candidates and run every suite
```

| Suite | Coverage |
| --- | --- |
| `lifecycle` | Packaged install, native DNS, crash recovery, conflicts, uninstall, offline runtime |
| `manager` | 0.1.1 migration, enrollment, dashboard sessions, updates, rollback and cleanup |
| `coredns` | A real CoreDNS on port 53 delegating a zone to Raymond on `127.0.0.43:1053` |
| `unit` | Unit and integration tests as root and as an ordinary account, including the privilege drop |

The guest kernel is the same version Apple Container ships, rebuilt from a checksum-pinned kernel.org archive with the dummy interface driver enabled. Containers, the network and staging files are removed on exit, including after a failure. Logs, the kernel and nothing else stay in the ignored `bin/guest` directory. To remove the cached image, run `container image delete raymond-systemd-test:local` and `docker image rm raymond-systemd-test:local`.

Guests are arm64, so this complements but does not replace the hosted Ubuntu amd64 and macOS arm64 acceptance jobs.
