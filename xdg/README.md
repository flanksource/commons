# Application storage

Use `xdg.CacheDir("app", "downloads")` for replaceable files and `xdg.DataDir("app", "postgres")` for databases. Both return a path and an error. Callers create directories with the permissions they need. Resolve an explicit application path or connection string first.

| Variable | Default when unset | Examples |
| --- | --- | --- |
| `XDG_CACHE_HOME` | `os.UserCacheDir()` on the host platform | `embedded-postgres/bin/16.9.0`, `telltale/jdks`, `oipa-cli/reconciliations` |
| `XDG_DATA_HOME` | `~/.local/share` | `captain/llm.db`, `gavel/postgres`, `uir/uir.db` |

Both variables must contain absolute paths when set. The helpers do not source a shell profile. Set them in the environment of each process, including services.

```sh
export XDG_CACHE_HOME="$HOME/.cache"
export XDG_DATA_HOME="$HOME/.local/share"
```

## Moving existing data

Changing either variable affects every application that uses it. Inventory existing contents first. Stop writers and back up each database before changing the environment. Copy a stopped PostgreSQL cluster's entire `data` directory, including WAL, under the application’s new PostgreSQL directory. Keep the same PostgreSQL major version. For SQLite, use a consistent backup or copy the closed database after checkpointing its WAL.

Verify the PostgreSQL system identifier, database list and active data directory. Run SQLite's `PRAGMA quick_check` on each copy. Keep the backups until each application has reopened its previous database. Never start two servers on the same cluster. Keep configuration files and credentials in their application configuration directories.
