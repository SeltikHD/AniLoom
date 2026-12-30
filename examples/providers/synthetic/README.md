# Synthetic Catalog

A fictional title and episode with a browser target on the reserved example.com domain. The example requests no host network permission.

```sh
aniloom providers add ./examples/providers/synthetic
aniloom providers info synthetic
aniloom providers enable synthetic --approve
aniloom providers doctor
aniloom search "Paper Moon" --provider synthetic --json
aniloom watch "Paper Moon" --provider synthetic --episode 1 --dry-run
aniloom providers disable synthetic
aniloom providers remove synthetic
```

The watch command calls the episode and playback operations. The dry run prints the typed target. The example page contains no video.
