# Quill Relay executable

The archive requires PostgreSQL 17. With PostgreSQL executables on PATH, start an isolated simulated campaign.

```sh
./local-db ./quill demo
./local-db ./quill serve -mode sandbox -demo -at 2026-03-12T14:00:00Z
```

Open [the local studio](http://127.0.0.1:7345). For persistence, set `QUILL_DATABASE_URL` to a dedicated database. The studio listens on loopback. Live X mutation is unavailable in this preview.

Verify the matching acceptance asset from the release. Run the verifier in the unpacked directory and use the path to the downloaded asset.

```sh
./quill verify "$(cat SOURCE_SHA)" /path/to/quill-relay-acceptance.json.gz
```

[Synthetic evidence and operating instructions](https://github.com/Aneesh495/quill-relay/tree/main/docs)
