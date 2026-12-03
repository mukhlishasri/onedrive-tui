# OneDrive TUI

A terminal interface for the [abraunegg/onedrive](https://github.com/abraunegg/onedrive) client, written in Go. It lets you sync, change settings, manage several accounts and control the background monitor from menus, without remembering command-line flags.

## Requirements

- The **abraunegg/onedrive** client, installed and on your `PATH`. See its [install guide](https://github.com/abraunegg/onedrive/blob/master/docs/install.md).
- Nothing else to install the released `.deb`. Building from source needs **Go 1.24 or newer**.

## Install on Debian / Ubuntu (.deb)

Download the latest `.deb` from the [Releases page](https://github.com/mukhlishasri/onedrive-tui/releases/latest), or fetch and install version 1.1.0 (64-bit Intel/AMD) directly:

```bash
wget https://github.com/mukhlishasri/onedrive-tui/releases/download/v1.1.0/onedrive-tui_1.1.0_amd64.deb
sudo apt install ./onedrive-tui_1.1.0_amd64.deb
```

After that, start it from any terminal:

```bash
onedrive-tui
```

The package installs a single file, `/usr/bin/onedrive-tui`, and has no package dependencies: the program is one statically linked binary, so installing it never pulls in or changes anything else. You install the `onedrive` client yourself, from whichever source you prefer.

To remove it again: `sudo apt remove onedrive-tui`. Your OneDrive profiles and settings are not touched.

## Build the .deb yourself

You need Go 1.24 or newer and `dpkg-deb`. From the repository root:

```bash
go run ./tools/mkdeb
sudo apt install ./dist/onedrive-tui_1.1.0_amd64.deb
```

Options for the packager:

| Flag | Default | Meaning |
| --- | --- | --- |
| `-version` | `1.1.0` | Version written into the package and shown by `onedrive-tui --version` |
| `-arch` | your machine's | Target architecture, for example `amd64` or `arm64` |
| `-maintainer` | your git user name | Maintainer field of the package |

## Run without installing

```bash
CGO_ENABLED=0 go build -o onedrive-tui .
./onedrive-tui
```

## Keys

| Key | Action |
| --- | --- |
| `↑` / `↓` | Move |
| `Enter` | Select |
| `Esc` | Go back |
| `q` | Quit (from the profile list or main menu) |

Every screen shows its own keys on the bottom line.

## Profiles

The first screen lists your OneDrive accounts. Each profile is a config folder: `~/.config/onedrive` is `default`, and `~/.config/onedrive-<name>` is `<name>`. The list shows whether each one is signed in and whether it is syncing in the background. Choose **+ New profile** to add another account. A profile can be removed from its main menu (see [Account](#account)).

## Main menu

The top of the screen always shows whether the profile is signed in, whether the background monitor is running, and which folder is synced.

### Sync

- **Sync now** runs one sync (`onedrive --sync`) and shows the output live. Press `x` to cancel.
- **Check sync status** reports whether anything is waiting to sync.
- **Check storage space** shows how much of your OneDrive is used (`--display-quota`).
- **Sync one folder…** syncs a single folder inside your sync folder, once (`--single-directory`). Type the folder relative to the sync folder, for example `Documents/Work`.
- **Full resync** rebuilds the client's local database from OneDrive (`--resync`). You need it after changing the sync folder, the skip rules or the sync list; the menu reminds you when that is the case.

  When you select it, you choose how to run it:

  - **Preview first** does a trial run (`--dry-run`) before anything is touched and lists what the resync would do. Press `y` to start the resync, `Esc` to cancel with nothing changed, or `Tab` to see the client's full trial-run output. The trial run reads the whole account, so the resync takes about twice as long in total.
  - **Resync now** skips the trial run and starts immediately.

  The preview groups the changes by direction:

  - **From OneDrive to this computer:** files to download, local items to delete, and locally changed files that would be kept as a renamed backup copy.
  - **From this computer to OneDrive:** new and changed files to upload, folders to create online, and items to delete from OneDrive.

If the background monitor is running, it is paused during a sync or a single-folder sync and started again afterwards, including when the sync fails or is cancelled.

### Background monitor

- **Start / Stop background monitor** turns continuous syncing on or off.
- **Live logs** follows the monitor's output.
- **Monitor details** shows how it is running and its process ID.

The `default` profile runs as the systemd user service `onedrive`. Other profiles, and systems without systemd, run the monitor as a standalone process that keeps going after you close the app. Its log is written to `~/.local/state/onedrive-tui/<profile>.log`.

### Settings

**Edit settings** shows the main options the client has, grouped by what they do: folders, direction, skipping, automatic sync and speed. Each row shows its plain-language name, its current value and, at the bottom of the screen, the name of the matching client setting, so the options are the same as in the client's own `config` file.

- `Enter` changes an on/off option or opens the value for editing. `d` puts an option back to its default. Other lines in the file are left alone.
- **Choose what to sync** is the first row of the **Folders** group. It opens an editor where you list the OneDrive folders or files to sync, one per line, for example `/Documents` or `/Notes/todo.txt`. Put a `!` in front of a path to leave it out; put those lines first. `Ctrl+S` saves. Only what you list is synced, in both directions. An empty list syncs everything. For a one-way sync, turn on **Only download** or **Only upload** instead.
- **Sync files at the top of OneDrive too** (`sync_root_files`) matters once the list is in use. Without it, files sitting directly in the top folder of OneDrive are skipped unless you list them.
- **Deleting** has four settings. **Keep a copy in Trash** (`use_recycle_bin`) keeps a local copy in Trash when OneDrive deletes a file. **Delete local files that were removed in OneDrive** (`cleanup_local_files`) does the opposite and removes them here. **Do not delete in OneDrive** (`no_remote_delete`) stops deletions made here from reaching OneDrive. **Treat deleting more than this many items as a mistake** (`classify_as_big_delete`, default 1000) protects against a large accidental delete.
- **Sync folders shared with you** (`sync_business_shared_items`) is for work accounts. It also syncs folders other people shared with you and added to My Files.
- Changing a setting that affects what is synced marks a **Full resync** as needed. The menu reminds you of it.

**Show full configuration** shows everything the client is using (`--display-config`).

### Account

- **Sign in** starts the client's login. Open the link it prints in a browser, sign in, then paste the address of the blank page you land on.
- **Sign in again** does the same for a profile that is already connected. It removes the saved login first, so it asks for confirmation.
- **Sign out** removes the saved login (`--logout`) and keeps the settings, the sync list and your files. Sign in again to resume syncing.
- **Remove profile** forgets the profile in this app: its sign-in, its settings in the client's config folder (`~/.config/onedrive-<name>`), its sync list and sync database, and its log. The background monitor is stopped first. It asks for confirmation.

  Your files are not deleted: neither the folder on this computer nor anything in OneDrive. The app refuses to remove a profile whose sync folder is inside its config folder, so synced files can never be removed that way.
- **Switch profile** returns to the profile list.

## Keeping syncs fast

A sync slows to a crawl when the folder contains huge numbers of small files, because every file and folder is a separate request to Microsoft. The usual cause is development folders such as `node_modules`: one project can hold tens of thousands of files, and they can all be recreated with `npm install`.

Exclude them under **Edit settings**, in **Skip folders with these names** (`skip_dir`). A plain name matches a folder with that name at any depth, and `|` separates several names:

```
node_modules|.git|vendor|dist
```

Then run **Full resync**; the preview shows the shorter list before anything happens. Folders that were already uploaded stay in OneDrive until you delete them there. The skip rule only stops the client from syncing them further.

## Troubleshooting

- **"The OneDrive client was not found"**: install abraunegg/onedrive and check that `onedrive --version` works in your terminal.
- **The build fails with missing `stdlib.h`**: build with `CGO_ENABLED=0` as shown above.
- **The monitor stops when you log out**: enable lingering for your user with `loginctl enable-linger $USER`.
- **A sync or resync preview runs for a very long time with lines about `node_modules`**: press `x` to cancel and see [Keeping syncs fast](#keeping-syncs-fast).
- **The preview lists nothing although you expect changes**: press `Tab` to read the client's full trial-run output.
