# DevDomain

[繁體中文](../README.md) | English | [日本語](README.ja.md)

Open the website you are developing at an address like `https://shop.localhost` on your own computer.

Start your server the way you usually do. DevDomain works out which project it belongs to, and `https://project-name.localhost` opens within a few seconds. After that, you can also start and stop the project and read its log from a web page. If you work on several branches at once with git worktree, each branch gets its own address, and you choose with one click which one the usual address leads to. Path rules, headers and passwords are set on the same page.

https and certificates are handled by [Caddy](https://caddyserver.com/), a web server with automatic https. It runs in a container and isn't installed on your computer.

![Groups, projects and domains are listed on the left. On the right is the selected project: whether each branch is running, and which addresses open it](images/projects.en.webp)

## What it does

| What you want to do | Where to look |
|---|---|
| Give every project and every branch its own https address, with no ports to remember | [Projects are detected automatically](#projects-are-detected-automatically) |
| Start and stop servers and read their logs from a web page | [Starting servers from DevDomain](#starting-servers-from-devdomain) |
| Start the projects you often use together, in order, with one click | [Starting several projects at once](#starting-several-projects-at-once) |
| Copy `.env` and install packages automatically on new branches | [Preparing new branches](#preparing-new-branches) |
| Start and stop containers, see their logs and usage, or create them from a compose file | [Starting and stopping containers](#starting-and-stopping-containers) |
| See what a request sent and what the server answered, then edit it and send it again | [Seeing the full content of requests](#seeing-the-full-content-of-requests) |
| Use mock responses while the backend isn't ready, or see your site on a slow or dropped connection | [Mock responses, a simulated network and more](#mock-responses-a-simulated-network-and-more) |
| Find which address fails or got slower, and export to Excel | [Activity](#activity) |
| Catch the mail your app sends, without really sending it | [Mail](#mail) |
| Open the site you are developing on your phone | [Viewing on a phone](#viewing-on-a-phone) |
| Connect a database on another host to a port on this computer | [Port forwarding](#port-forwarding) |
| Compare the speed before and after a change | [Load testing](#load-testing) |
| Let AI tools look up projects, read logs and start servers | [Using it with AI tools](#using-it-with-ai-tools) |

## What you need

Docker or Podman, either one, with `compose` available. Docker Desktop and Podman Desktop both work.

**Docker or Podman must be running before you start DevDomain.** Opening Docker Desktop starts Docker. On Windows and macOS, opening Podman Desktop doesn't always start Podman, so run this too:

```powershell
podman machine start
```

### Where it runs

| System | Notes |
|---|---|
| Windows | For projects on a Windows drive. It also sees [containers inside WSL](#containers-inside-wsl) |
| WSL | For projects inside WSL. Install from the WSL terminal, and keep using your browser on Windows |
| Linux | With Docker or Podman. The certificate is added automatically on Ubuntu, Debian, Fedora, Arch, openSUSE and Alpine |
| macOS | Has automated tests, but hasn't been fully used on a real Mac yet |

Install DevDomain where your projects are. Don't run it on Windows and in WSL at the same time, because both use the same ports.

## Get started

1. Open a terminal and run one line. It downloads about 60 MB and opens the DevDomain page when it's done.

   **Windows** (PowerShell):

   ```powershell
   irm https://github.com/Mukula1221/DevDomain/releases/latest/download/install.ps1 | iex
   ```

   Windows asks whether to install a certificate. Click “Yes”. You don't need administrator rights.

   **macOS, Linux and WSL**:

   ```sh
   curl -fsSL https://github.com/Mukula1221/DevDomain/releases/latest/download/install.sh | sh
   ```

2. Start your project's server the way you usually do, for example with Visual Studio or `npm run dev`. The project appears on the left of the DevDomain page by itself. Click “Open” to see it over https.

It is installed in `%LOCALAPPDATA%\Programs\DevDomain` on Windows and in `~/.local/share/devdomain` on macOS and Linux. To install it somewhere else, set the environment variable `DEVDOMAIN_FOLDER` first. When you install it in WSL, Windows also asks whether to install a certificate. Click “Yes” there too.

**If you'd rather not run a line from the web**, download `DevDomain-<version>.zip` from [Releases](../../../releases) and extract it to a folder you won't move. On Windows, double-click `install.cmd`. On other systems, run `./devdomain.sh install`. When you double-click it, Windows may warn that the file came from the internet. Click “More info”, then “Run anyway”, or just “Run”.

To open the DevDomain page later:

- Windows: click the icon near the clock, or open DevDomain from the Start menu.
- macOS and Linux: open <https://devdomain.localhost>.

**If something is wrong**, look at “Help” on the DevDomain page first. It checks your environment and explains how to fix problems. If the page doesn't open, open a terminal in the DevDomain folder and run:

```powershell
.\devdomain doctor
```

Commands in this document are written for Windows. On macOS and Linux, replace `.\devdomain` with `./devdomain.sh`.

### Only the container

If you don't want to install anything on your computer, one `docker run` is enough. Podman works the same way:

```sh
docker run -d --name devdomain --restart unless-stopped -p 127.0.0.1:80:80 -p 127.0.0.1:443:443 -p 127.0.0.1:443:443/udp -p 127.0.0.1:8900:8900 -v devdomain_data:/data ghcr.io/mukula1221/devdomain
```

Open <http://localhost:8900>. Domains you add yourself, https, path rules and logs all work. A container can't see the programs and files on your computer, so projects don't appear by themselves, and you can't start servers or open folders on your computer.

Port forwarding and mail work too, but their ports have to be opened as well, such as `-p 127.0.0.1:1025:1025` for mail. The page shows what to add.

If you want those later, run the line shown under “Help”. It installs the same version and keeps your settings and certificate.

To update, `docker pull` the new image, remove the container and run the same command again.

## The tray icon

On Windows, an icon appears near the clock after `.\devdomain up`. Click it to open the DevDomain page. Right-click it for this menu:

| Item | What it does |
|---|---|
| Open DevDomain | Opens the DevDomain page |
| Running projects | Opens a project's domain. The copy in use is shown on the right |
| Start a group, Stop a group | Starts a [group](#starting-several-projects-at-once) in order, or stops it. Only there when you have groups |
| Start a project | Starts the servers that aren't running yet and notifies you when they're ready |
| Update to 0.29.0 | Only there when a new version is out. Asks first |
| Close DevDomain | Same as `.\devdomain down`. Asks first |

Windows 11 puts new icons under `^` at first. Drag the icon out to keep it visible. If you don't want the icon, turn it off in Windows under Settings → Personalization → Taskbar.

You also get a notification when a server started from DevDomain stops on its own. Click it to open that project.

macOS and Linux have no icon. You can still open <https://devdomain.localhost> without remembering a port.

## The DevDomain page

![“Overview” lists your groups, projects and domains. You can open, start, stop or pause each one from its row](images/overview.en.webp)

The first thing you see is “Overview”. It has the sections below, with running ones first. Empty sections are hidden:

| Section | What's in it |
|---|---|
| “Needs attention” | Projects that failed to start or stopped on their own, and ports taken by something else. You can try again or read the log right there |
| “Groups” | [Projects you often use together](#starting-several-projects-at-once). One click on “Start” starts them all in order. Once started, it says for each server whether it is running, failed or waiting. Click a failed one to open its log |
| “Projects” | The location of the main folder. For running projects, also the port, or how many branches are running. You can open and stop them. Stopping stops the whole project, and asks first if some of it wasn't started from DevDomain |
| “Domains without a project” | Domains that only know where they lead. You can open and pause them. If a target can't be reached, it says which one isn't responding. The address stays connected and works again once the target is up |
| “Containers” | [Containers that got a domain automatically](#domains-for-containers). You can open and stop them. “See all” goes to the “Containers” page |

Projects that aren't running have a “Start” button, and paused domains have “Resume”. You can also select several and click “Start selected” to start them all at once. Your selection is remembered, so you only need to select your daily set once. If they have to start in a certain order, use a [group](#starting-several-projects-at-once).

If a project says “No start command yet”, click those words to enter one. After that you can start it from DevDomain.

The list on the left shows groups first, then projects and domains without a project. The dot shows the current status, and green means running. Expand a project to see its domains. What you expanded is remembered.

You can collapse the left side with the icon next to DevDomain. Only the icons stay, and the page gets wider. While it is collapsed, click “Projects and groups” or “Search” and the list opens beside it. Your choice is remembered. There is no collapsing at phone width.

Click a project to see all of it on the right:

| Tab | What it shows |
|---|---|
| “Status” | Whether each branch is running, which addresses open it, why a start failed, and the group it starts with. Below are the project's domains. Click one to go to its settings |
| “Log” | What the servers print. Only servers started from DevDomain have a log |
| “Requests” | Who opened which address, which target it went to, the status code, and how long it took. Click a row for details. It can also [record the full content](#seeing-the-full-content-of-requests) |
| “Load test” | How many people the server can handle at once, and whether a change made it faster or slower. See [Load testing](#load-testing) |
| “Settings” | The name, the domains, the port and start command of each server, the group it starts with, and the files to copy to new branches |

The label before the title says whether this is a project, a domain or a container.

**Projects, groups, domains and containers can each have a description** of up to 100 characters. Fill it in under “Settings” for the first three, or choose “Edit description” in “More actions” for a container. All of it is shown below the title. Lists cut off what doesn't fit, and you can hover to read the rest. The project list for AI tools includes it too.

**Forms are checked as soon as you stop typing**, so you don't have to click “Save” to find out what's wrong. Passwords, ports already in use and Caddy syntax are only checked when you save.

Click a domain to see its [settings](#domain-settings) and requests. Starting, stopping and logs are on the project. Things you don't do every day, such as pausing a domain, opening the folder or deleting, are under “More actions” next to the title.

- **Find a project or domain**: press `/` or `Ctrl+K` and type. Use the arrow keys to choose and Enter to open.
- **Start without opening**: move the mouse over a project on the left, and “Start” or “Stop” appears on the right.
- **Stop all servers or pause all domains**: at the top right of “Overview”, or in the status at the bottom left. Pausing domains leaves the servers running, but their addresses stop working. Restarting Caddy is also in the status at the bottom left.
- **Find what fails, what got slow and who changed something**: click “Activity” at the bottom left. You can also [export](#activity) it for other tools.
- **“Appearance and language”**: click the palette at the bottom left to choose light, dark or the same as your system, one of six colors, and the [language](#languages). Your choice is remembered, even in another browser.

![The page in dark mode, with the panel for light or dark, six colors and the language](images/dark.en.webp)

## Languages

The DevDomain page, the tray icon and its notifications, the page shown when a domain can't be opened, and error messages are available in 18 languages: 繁體中文, 閩南語, English, 日本語, 한국어, Deutsch, Español, Français, Bahasa Indonesia, Italiano, Polski, Português (Brasil), Türkçe, Tiếng Việt, Русский, العربية, हिन्दी and ไทย.

- **It follows your browser by default**, and uses English if your language isn't available. To change it, click the palette at the bottom left. Taiwanese Hokkien (閩南語) has to be chosen there, because browsers don't offer it.
- **Commands, the installer and the instructions for AI tools are only in Chinese and English.** They follow your system's language, or the language you chose on the DevDomain page. To set it yourself, use the environment variable `DEVDOMAIN_LANG`, for example `en`.

Except for Chinese, the translations haven't been reviewed by native speakers yet. If something reads oddly, please [open an issue](../../../issues/new/choose). [CONTRIBUTING.md](../CONTRIBUTING.md#翻譯--translations) explains how to fix a translation or add a language.

## Managing projects

- **Add a domain or a server**: use the project's “Settings”. The project is already filled in.
- **Delete a project**: click “Delete” under “More actions”. Its domains, start command and logs are deleted with it, and it's stopped first if it's still running. You see a list before anything is deleted. The folder on your computer isn't touched, and the project appears again if you start its server later.
- **Delete a domain**: click “Delete” under “More actions” on the domain. This also asks first. A server used only by this domain is removed with it. If the domain wasn't connected to a project, you can click “Undo” in the notification.
- **Remove only one server**: in the project's “Settings”, click the trash can at the top right of that server.

With a command, it's `.\devdomain server rm shop`. Add `--only api` to remove just one server. Stop it before removing it. Domains you saved are deleted separately with `.\devdomain rm`.

## Projects are detected automatically

The project has to be in git. The domain is named after the project folder, and you can change it in the project's “Settings”. This feature has been tested on Windows and Linux, but not yet on macOS.

| Address | Opens |
|---|---|
| `https://shop.localhost` | The website of `shop` |
| `https://api.shop.localhost` | Another server of `shop`. The first part comes from the folder name |
| `https://shop-fix-cart.localhost` | The website of the `fix-cart` worktree |

If a project has several servers, the one with the website gets `shop.localhost`. If there's no website, the first one found gets it. You can change this in the project's “Settings”.

**Several branches at once.** “Status” lists the main folder and every branch, with the addresses that open them. For example, `https://shop-fix-cart.localhost` always opens `fix-cart`. `https://shop.localhost` and `http://localhost:3000` can only lead to one of them. Click “Use this branch” to switch them over. You don't need to change the project's config files. Reload pages that are already open.

**The usual port** is the port written in the project's config files, such as 3000. It's detected the first time. If the guess is wrong, change it in “Settings”.

**A new server takes about 3 seconds to appear.** DevDomain has to connect to it to find out whether it's a website, and connecting too early would disturb programs that only accept one connection, such as tests. Servers on their usual port, or started from DevDomain, appear right away.

**Projects stay in the list once they've been seen.** A project is remembered after running for more than 10 seconds, and it's still there after you stop it, restart the computer or update DevDomain. To remove it, click “Delete” under “More actions”. It appears again if you start its server later. If the project folder is deleted or moved, “Folder not found” is shown and you can delete the project right there. If only one server's folder is deleted, you never set anything for that server and no domain points to it, it leaves the list by itself after a minute or two.

**Servers started by tests aren't listed**, such as those in `test` or `tests` folders, projects that use xUnit, NUnit or MSTest, or programs named like `XXX.Tests`. If you do want one listed, start it once with `devdomain run`.

**If “Help” says “Some servers are open to the whole network”**, a server is listening on every address and other people on the same network can connect to it. Start it with `--host 127.0.0.1` (`-H 127.0.0.1` for Next.js) so only this computer can connect. The domains keep working.

**Redirect to https.** Turn it on in the project's “Settings”, and opening `http://localhost:3000` in a browser takes you to `https://shop.localhost`. If the project has a sign-in, register the https address with the sign-in service first.

**CORS** is handled for you when a project's https domain calls the project's other servers. In production, the project still has to set it up itself.

**Servers whose project isn't recognized** are at the bottom of the list on the left. You can give one a domain, [add a project](#adding-a-project-yourself), or choose the project it belongs to. Once it has a domain, it moves up. Common reasons:

- The server was started as administrator.
- The build output is copied out of the project before it runs.
- The project isn't in git.

## Adding a project yourself

If you don't want to wait for a project to appear, or its server isn't recognized, add it yourself:

- **No domain yet**: click `+` above the search box, choose a folder, then click “Add and start”.
- **Already a domain with only a port**: fill in “Server folder” in the domain's “Settings” and click “Save”. It then becomes part of a project. If the original server is still running, the domain isn't interrupted. After you stop that server yourself, “Start” runs it from here.

The start command can usually be guessed. If not, enter it yourself. If you choose the folder of a whole project, the folders inside it that can be started are listed. The folder has to be in git and on a drive of this computer.

If a project has several servers, add them one by one. They all go into the same project. If each has its own domain, each domain only controls its own server.

With a command, it's `.\devdomain server add C:\work\shop\web`, optionally followed by `command="npm run dev"`, `name=my-shop` or `port=3000`.

## Domain settings

![“Settings” of a domain: its name, where it leads, and the status and weight of each target](images/domain.en.webp)

“Settings” is the same page for every domain, whether it appeared automatically, leads to a project, or only has a port:

- **Domain**: a site can have several. The first one is the main one.
- **“Where it leads”**: if you choose “Project”, the domain leads to the project instead of a fixed port. It follows when you switch branches, and CORS is handled.
- **“Server folder”**: only for domains with just a port. Once you choose a folder, it's added to a project and can be started from DevDomain.
- **“Path rules”**: for example, send `/api` to the `api` server of `shop`. Both switch together when you switch branches.
- **“Advanced”**: headers, CORS, [sign-in](#passwords-and-sign-in), [certificates](#certificates), timeouts, and your own Caddyfile directives.

[Mock responses, a simulated network and more](#mock-responses-a-simulated-network-and-more) are next to it, under “Simulate”.

To change an automatic domain with a command, save it first with `.\devdomain save shop`. You can add another domain name, such as `.\devdomain save shop my-shop`.

## Seeing the full content of requests

![A failed request: its status, how long it took and the response body, with buttons to resend it, edit it first or save it as a mock response](images/capture.en.webp)

Click “Record full content” under “Requests” of a project or domain. Click a request made after that to see its headers, body and WebSocket messages, even while it's still running.

- **“Send again”** sends the request as it was. “Edit and send” lets you change the method, path, headers and body first. The result is compared with the original. Requests only go to your own domains.
- **“Save as mock”**: the same request gets this response from then on, without asking the server.
- **Copy as curl, PowerShell or fetch**, ready to paste and run. For all of them together, click “Export” and choose HAR, which browser developer tools and many testing tools can read.
- **Cookies and tokens are hidden** until you click “Show”. They are masked by default when you export, and content that isn't text is left out.
- **Saved to files, however long you record**: nothing is lost if DevDomain crashes, is updated or your computer restarts, and recording carries on if its time isn't up. It turns itself off after an hour. You can change that, or choose “No time limit” to record until you click again. The first 512 KB of each body is kept.
- **You choose how long to keep it**: 7 days at first. Enter a number of minutes, hours or days, or choose “Keep forever”. A new file is started at 1 GB, and all files together take up to 10 GB, after which the oldest is deleted. With “Keep forever”, recording stops instead and says why. Your sites aren't affected.
- **It includes passwords and cookies**, which stay on your disk. When you no longer need them, click “Clear”. They are really removed from the files.

You can change these numbers under “Advanced” in “Settings” at the bottom left.

Requests made before you turned it on, and pages opened directly at `http://localhost:3000`, have no content to show.

## Mock responses, a simulated network and more

![“Simulate” of a domain: mock responses, text replacement and custom error pages each have a list, and each entry can be turned on or off](images/simulate.en.webp)

These are under “Simulate” of a domain. All of them are off by default. Whatever is on is shown below the title, so you don't forget to turn it off:

| Setting | When to use it |
|---|---|
| “Mock responses” | The back end isn't ready, or you want to see what the page does when it fails. Write the path and what to answer. `*` stands for anything |
| “Simulated network” | To see how a page behaves when the network is slow, unreliable or suddenly gone. Presets for 3G, slow 4G and fast 4G are included |
| “Rate limit” | To see what happens when the page gets a 429 |
| “Cache” | To keep the answers to GET requests when the back end is slow. Requests with cookies aren't kept by default. Press `Ctrl+F5` to ask the server again |
| “Mirrored requests” | To run an old and a new version side by side. Each request is also sent to the other one, and the result is under “Requests” |
| “Text replacement” | To replace production addresses in responses with local ones |
| “Custom error pages” | For errors such as `404` or `5xx`, show a page of the website, such as `/404.html`, or the content you write here. Only pages shown in a browser are replaced |

Commands work too, such as `.\devdomain edit shop network=on networkDelay=500ms`.

## Starting servers from DevDomain

Once a project has run, or you've [added it yourself](#adding-a-project-yourself), it has a “Start” button. It starts the servers that aren't running yet, and doesn't start a second copy of ones you already run in Visual Studio. While starting, the latest line of the log is shown below the branch. You get a notification when it's ready.

- **Start a branch**: click “Start” for that branch in “Status”. If another branch is still running, the usual address stays with it. Click “Use this branch” to switch. If the project has several servers, use the arrow next to the button to start just one. Two branches can run at the same time, because DevDomain gives every server a free port.
- **Read the log**: on the “Log” tab. If you started a server yourself, its log is in its own window.
- **Start command**: detected automatically. Projects with a `package.json` use `npm run dev`, and ASP.NET Core uses `dotnet run`. For others, enter it in “Settings”, with `{port}` where the port goes, for example `python app.py --port {port}`.
- **SDK and Node versions**: chosen automatically to match the project, only for that run and without changing the project's files. The version used is at the top of the server log.

  | Project | Looks at | Chooses from |
  |---|---|---|
  | .NET | `global.json` | Every dotnet on this computer, including those installed in your user folder |
  | Node | `.nvmrc`, `.node-version`, `volta` in `package.json` | Versions installed with nvm, fnm or volta |
  | Python | `.venv`, `venv` | The project's own virtual environment |

- **Environment variables**: enter them under “Advanced” in “Settings”, one per line, such as `JAVA_HOME=C:\jdk-21`. This is how you choose a version for Java, PHP or Ruby. To add a folder to PATH, write `PATH=C:\jdk-21\bin;%PATH%`. If you set PATH yourself, versions are no longer chosen automatically. They're stored as plain text on this computer, so don't put passwords there.
- **Always run one of them in Visual Studio**: in the project's “Settings”, turn off “Start together with the project” for that server.
- **Projects you often use together**: put them in a [group](#starting-several-projects-at-once). To stop everything, click the status at the bottom left, then “Stop all servers”.
- **Start when the URL is opened**: under “While developing” in “Settings”, check “Start automatically when the URL is opened”. If you open `https://shop.localhost` while the server isn't running, it starts by itself and the page appears once it's ready. If it can't start, the page shows the last lines of the log and doesn't keep retrying.
- **Stop when nobody is using it**: enter a time such as 30 minutes in “Stop when unused for” to save memory. It won't stop while a page is still open. The last line of the log says why it stopped.
- **See browser errors too**: check “Write browser errors to the log”. Errors in the page then appear next to what the server prints, marked with `[browser]`. AI tools see them when they read the log.
- **Tell branches apart**: check “Show the branch in the corner”. The bottom right corner of the page shows which branch it is. Click it to hide it.
- Servers started from here stop when you close DevDomain.

These four only work on domains such as `https://shop.localhost`, not when you open `http://localhost:3000` directly.

You can also start a server in your own terminal. `devdomain run` gives it a free port and connects it to its project. Everything else works as if you ran it directly:

```powershell
devdomain run npm run dev
```

After installing, the `devdomain` command works in any folder.

If the command contains quotes or special characters, put the whole line in quotes. On Windows, write `\` before double quotes inside it:

```powershell
devdomain run 'node -e \"console.log(1)\"'
```

In cmd, use double quotes on the outside too.

### Starting several projects at once

![A group with four steps: first the database containers, then auth, then the api and the web of shop](images/group.en.webp)

Put projects you often use together in a group, and one click on “Start” starts them all in order. Click + at the top left, choose “Group”, select projects and containers, then drag each item to the step it belongs to, or use “Move up” and “Move down”. For example, `auth` in step 1, the `api` of `shop` in step 2 and the `web` of `shop` in step 3.

- **You set the order.** DevDomain doesn't guess which one is the frontend or the backend. Everything in a step starts together, and a step starts only after everything before it is ready.
- **Projects can't wait for each other.** They only wait for earlier steps, so no order gets stuck.
- **If an earlier one fails**, the later ones pause and say what they're waiting for. Fix it and click “Try again”, and the rest carry on by themselves. If you don't want to wait, click “Start now”.
- **A project can be in several groups**, in a different step in each. Stopping a group leaves what another group still uses.
- **Databases can go in too.** Put a whole compose project in step 1, for example, and the servers wait until it's ready. See [starting and stopping containers](#starting-and-stopping-containers).
- **Start the whole group from a project too**: choose a “Group to start with” in the project's “Settings”. If the project isn't in that group yet, it's added to the last step. It also applies when a URL or an AI tool starts the project.

Saved groups appear in the list on the left, where you can start and stop them. Click the name to see how each step is doing, try failed ones again and read their logs. Change the order in “Settings”. If one server fails to start, the dot of the group turns red.

If something isn't ready after 2 minutes, the next step starts anyway and the log says so. Change the time in “Settings” at the bottom left, under “Startup” → “Groups and new branches”. Choose “Keep waiting” and it never starts early. A server that isn’t a website never counts as ready, so click “Start now” for the ones after it.

If you had already chosen projects that start together in a project's “Settings”, they are turned into a group when you update, all in step 1.

### Preparing new branches

A new worktree has no `.env` and no `node_modules`, so it can't start. Under “While developing” in the project's “Settings” you can choose:

- **Files to copy to new branches**: one per line, such as `.env`, written like `.gitignore`. You can also click “Choose files”. They're copied from the main folder before a new branch starts. Only files ignored by git are copied, and files the branch already has are never replaced.
- **Install when missing**: installs packages first when there is no `node_modules`. Each branch gets its own copy. The project needs a lockfile, such as `package-lock.json`. Without one, you still see the command to run. If you leave this off, you can click “Install and start” in the failure message to install just this once.

If the project has a `.worktreeinclude`, it's followed too, with nothing to set up. Claude Code also reads this file when it creates a worktree.

If the files to copy are larger than 100 MB in total, nothing is copied and the branch doesn't start. Change the limit in “Settings” at the bottom left, under “Startup” → “Groups and new branches”.

### Bringing back the last servers

Under “Startup” in “Settings” at the bottom left, you can select:

- **Bring back the servers that were running**: when DevDomain opens, the servers that were running start again, and each address leads to the same branch as before. Servers you stopped yourself stay stopped.
- **Open DevDomain when I sign in to Windows**: you don't have to open it yourself after a restart. It waits until Docker or Podman is open, and never opens them for you. macOS and Linux don't have this option.

## Using it with AI tools

DevDomain has an MCP server, so AI tools such as Claude Code, Codex and VS Code can look up projects, read logs, and start and stop servers. The AI doesn't have to pick ports, and it doesn't touch the page you're looking at.

Go to “AI tools” under “Help”, copy the command and run it once. For Claude Code, it's:

```powershell
claude mcp add --transport http --scope user devdomain http://127.0.0.1:8900/mcp
```

Then start a new conversation and ask the AI to “list the DevDomain projects”. After that, just ask it to start the server when you're working in a project.

- **If the DevDomain page has a password**, create a token in “Settings” → “Password” first. The full command for each tool is there.
- **The AI can't change domains or settings**, it can't choose what command to run, and it can't share anything.
- **The AI can read the mail your app sends.** For example, ask it to sign up for an account and check that the confirmation email was sent. Click “Start receiving mail” under “Mail” first. The AI can't delete mail.
- **It can only stop servers started from DevDomain.** It doesn't touch the ones you run in Visual Studio.
- **It can read the full content of requests**, but only after you turn on “Record full content”. The AI can't turn it on.
- **Whatever starts together still does**: if the project has a group to start with, the projects and containers in it start for the AI too. The AI can't start or stop containers by themselves.
- **It has to ask before switching.** Claude Code asks you every time before it changes which copy an address leads to. Other tools follow their own rules.
- **Servers you asked it to start keep running** until you tell it to stop them.
- **It can only start projects in the list.** For a new project, the AI starts it once with `devdomain run`, following the instructions from DevDomain. After that, the project is remembered.
- **It can also look up what happened**, such as when a server crashed or who switched a branch, or only list slow requests.
- **Sensitive data is masked first.** Passwords, tokens, email addresses, mobile numbers and Taiwanese ID numbers in logs, mail and addresses are replaced with text such as `<redacted:secret>`. Things without a fixed format, such as names and postal addresses, can't be masked.
- **Letting the AI start a project means letting it run that project's start command.** The AI can edit `package.json`, and starting the project then runs whatever it wrote.

If you no longer use it, run `claude mcp remove --scope user devdomain`.

Scripts can read `devdomain server --json`, which lists the addresses and ports of every project and branch, and why a start failed.

## Using another host

If you don't want to run a service on your computer and would rather use your test environment, open “Advanced” in the project's “Settings”, enter “Address on another host” and turn it on. The server's usual port and domain then both lead there. `localhost:5200` in the config files of your other projects doesn't need to change, and CORS is handled.

This doesn't suit services with a sign-in, because sign-in cookies usually only work on their own domain.

For databases and other things that aren't websites, use [port forwarding](#port-forwarding).

## Adding a domain yourself

Click `+` above the search box, choose “Domain”, then choose “Where it leads”:

| Where it leads | When to use it |
|---|---|
| “Project” | Another domain for a project. “+ Add project” at the bottom of the list adds one and selects it |
| “Server” | The target is on another computer, in a container, or not in git |
| “Folder” | Look at the files in a folder on your computer without a server, such as a built `dist` or a report |
| PHP | The website is written in PHP and runs on PHP-FPM. You don't need nginx or Apache in front of it |
| “Redirect” | Go to another address |
| “Fixed response” | Always answer with the same content, such as a fake API |

For example, choose “Server”, enter `shop` as the domain and `5173` as the target. `https://shop.localhost` then shows the website running on `localhost:5173`. If an automatic project has the same name, the domain you added is used.

- **Change the order**: drag it, or use “Move up” and “Move down” under “More actions”.

- **“Folder”** needs a full path on this computer. Folders shared by other computers can't be used. If there's no `index.html`, the files are listed. Files and folders starting with a dot, such as `.env` and `.git`, are never shown.
- **PHP** needs the port of PHP-FPM (usually `9000`) and the website's folder. For Laravel, that's the `public` folder. Images and CSS are served directly. `.php` files and all other addresses go to PHP. If PHP runs in a container, enter where the same folder is inside the container under “Folder as PHP sees it”, such as `/var/www/html`. If you see `File not found.`, this is usually what's wrong.
- **It doesn't matter which address of this computer the server listens on.** You don't need to change its start command. Only when `devdomain-host` isn't running does the server have to listen on `127.0.0.1`, or on `172.17.0.1` if Docker is installed directly on Linux.
- **https targets** are reached directly from the container and have to listen on `127.0.0.1`. If a target can't be reached because it listens on another address, the domain's “Settings” explains it.

### Several targets

A domain can have several targets, such as two copies of the same backend, or a new and an old version:

- **How requests are shared**: by default, “Load balancing” uses the targets in order, and the next one is only used if the previous one is down. They can also take turns, be picked at random, or go to the least busy one. The same person can always get the same target, based on a cookie, the source address, a header or a URL parameter. When they take turns, each target can have a weight, such as 3 to 1.
- **Turning one off**: check “Don’t use for now” and requests go to the others. There's no need to delete it and enter it again.
- **Failing targets are skipped**: if a target can't be reached, the next one is used right away, and the failing one is tried again after 2 seconds. Under “Advanced”, “When a target fails” can also count status codes such as `502` as failing, or check a path such as `/healthz` regularly.
- **How they're doing**: the domain gets a “Target” tab. It shows whether each target is healthy, how many requests it's handling, and how many it got, how many failed and how fast they were in the last hour.

Don't put two different services together. Use “Path rules” to send a path such as `/api` to the other one.

If your server restarts whenever you save a file, fill in “Wait while the server restarts” under “When a target fails”, for example 10 seconds. Requests then wait for the server instead of failing. This also works with a single target.

### Conditions

“Path rules” can have conditions: the method, a header, a URL parameter or a cookie. For example, requests to `/api` with `X-Version: 2` can go to the new version and the rest to the old one. A rule without a path applies to the whole domain.

The path sent to the target can be replaced too. For example, `/api/users` can reach the backend as `/v2/users`.

## Domains for containers

Websites opened with docker or podman can get an https domain too. First turn on “Give containers a domain too” under “Auto-detection” in “Settings”.

| How it was started | Address |
|---|---|
| compose, `web` in the project `shop` | `https://web.shop.localhost` |
| Anything else, with the name `blog` | `https://blog.localhost` |

- **Only containers with a published port that serves a website are listed.** With several ports, the website on the lowest port inside the container is used. Databases aren't listed.
- **If a project or a domain you added has the same name**, that one wins.
- **To change its settings**, click the container on the left and click “Save as a domain”. It then becomes a domain you added yourself.
- **Containers you stop in a terminal stay in the list for 10 minutes.** Ones you stop from DevDomain stay, so you can start them again at any time.

Labels set the name and the port:

```yaml
services:
  web:
    ports: ["8080:3000", "9090:9090"]
    labels:
      devdomain.domain: "shop"   # https://shop.localhost. api.shop works too
      devdomain.port: "3000"     # The port inside the container
      # devdomain.enable: "false"  No domain
```

DevDomain looks every 10 seconds, which you can change on the same page. How long stopped containers stay and how long to wait for docker are `containerKeep` (`10m`) and `containerWait` (`10s`) in `host\projects.json`. In the cmd version, set `containers` to `true` there. Run `.\devdomain down` before you change them.

## Starting and stopping containers

![The “Containers” page: one card for each compose project, with how many are running, CPU, memory, domains and ports](images/containers.en.webp)

“Containers” at the bottom left lists every container in Docker and Podman, including stopped ones. Containers that aren't websites, such as databases, can be started, stopped and restarted too, and you can read their logs. You can search at the top, or show only running or stopped ones. DevDomain itself is listed too, but you can only read its log.

- **Each compose project is one card**, which you can start and stop as a whole. It shows how many containers are running and how much CPU and memory they use. Containers not opened with compose are at the bottom.
- **Click a container, or the title of a card**, to see its details. Pick another one on the left. The log is in the middle, and the changes in usage, addresses and volumes are on the right, which you can hide. Usage is only read while this page is open, and isn't stored.
- **Domains and ports are shown**, such as `https://web.shop.localhost` and `localhost:5433`. If something looks like a website and has no domain yet, choose “Create domain” in “More actions”.
- **The groups it's in are shown**, and clicking one takes you there. If it's in none yet, choose “Add to groups” in “More actions”.
- **“More actions”** can also open a terminal inside the container, copy its address and open the folder of the compose file.
- **Stopped containers can be deleted.** The volumes that hold their data are listed, and you choose which to delete too. None are selected at first, and ones used by another container can't be selected.

To start containers first and the servers once they're ready, put them in the same [group](#starting-several-projects-at-once). Click “Add to groups” on the “Containers” page, or select them in the group's “Settings”:

- **You can select a whole compose project**, or expand it with the arrow on the left and select only some.
- **What you select goes first.** You can drag it to another step. A group can also hold only containers.
- **If one fails to start**, the servers after it wait and you see why. Fix it and click “Try again”, or start it somewhere else, and the rest carry on by themselves.
- **Stopping the group stops its containers too**, no matter where they were started. Ones that another running group uses keep running.

When a domain leads to a container that is stopped, “Overview” and the page shown instead say which one. You can start it right there in “Overview”.

A container with a health check counts as ready once the check passes. If `docker compose down` removed it, it's created again from the same compose file the next time the group starts, together with `compose.override.yaml` if there is one. “Start” on the “Containers” page only starts what already exists, and doesn't apply changes to the compose file.

Stopping only a project leaves containers running, because several projects often share one database. DevDomain never deletes containers, images or volumes by itself.

### Creating from a compose file or Dockerfile

Click + at the top left, choose “Container”, then choose a folder. DevDomain lists the compose files and Dockerfiles in it. You don't fill in what the file already says. It only asks for what's missing, and fills in what it can read from the file:

| File | What to fill in |
|---|---|
| Compose file | The name, which services to start, and the values left as `${VARIABLE}` in the file. Ones that already have a value in `.env`, your computer's environment variables or the file itself are under “Variables that already have a value”, so you can skip them |
| Dockerfile | The name, port, environment variables and folders to keep. “Advanced” has the build folder, stage and arguments |

- **Port**: with `3000`, a free port is chosen for you. With `8080:3000` it's always 8080. Only this computer can connect.
- **If a port is already in use**, nothing is added, and you see which container or program is using it.
- **If you already added the file**, you see which one it is in the list. Click “Open settings” to change it. To run a second set from the same file, click “Add another set” and use a different name and ports.
- **Folders to keep**: `/data` is kept in a volume. `./src:/app/src` uses a folder on your computer.
- **While building**, you see the latest line, can read the full log and can click “Stop”. Failures are listed under “Needs attention” in “Overview”, where you can try again.
- **When the files or settings change**, it says so, and nothing is recreated until you click “Apply”. After changing your code, choose “Rebuild” in “More actions”.
- **“Download the latest image”** is in “More actions” too. The containers are recreated from the new images, and data in volumes is kept. You first see which images it affects. Set a version for databases in the file, such as `postgres:18`. Otherwise a new major version may not be able to open your existing data. While it downloads, you see which image it's on and how far it is. Click “Cancel” to stop, and the containers keep running as they were.
- **After you delete the container**, it stays in the list and “Start” creates it again. To get rid of it, choose “Remove from list”, which leaves the container alone.
- **Values you fill in replace the same names in `.env`**, and in your computer's environment variables, but only when you start from DevDomain. `.env` isn't changed, so running `docker compose up` in a terminal still uses it.
- **What you fill in is stored as plain text** in the `host` folder, so put passwords in `.env`.

This needs `docker compose`. With podman, install compose separately. Building may take up to 30 minutes, folders are searched 2 levels down, and lists of more than 8 projects or containers can be searched. These are `buildWait` (`30m`), `lookDepth` (`2`) and `searchFrom` (`8`) in `host\projects.json`. Run `.\devdomain down` before you change them.

### Containers inside WSL

If Docker or Podman is installed inside WSL, without Docker Desktop, DevDomain on Windows can still start and stop the containers there, and websites get a domain too. The WSL they're in is shown next to them, and commands write it as `shop-db@Ubuntu`.

- **A closed WSL isn't opened.** To use a container in it, click “Start” next to that WSL at the bottom of the “Containers” page.
- **WSL closes by itself after about 15 seconds without use**, and its containers stop with it. Ones you start from DevDomain, or that already have a domain, keep WSL open until they have all stopped.
- **A compose file in the project** can be started with the Docker inside WSL too.

This was tested with podman on Windows and Linux, docker on Linux and docker inside WSL, but not yet with Docker Desktop.

## Activity

![Every request with its time, status, address, target and response time. You can search, filter and export at the top](images/requests.en.webp)

“Activity” at the bottom left has four tabs:

| Tab | What it shows |
|---|---|
| “Requests” | Every request. Click a row for details: the target and branch it went to, how long until the first response, the browser, and why it failed |
| “Statistics” | How many requests each domain and path gets, how many fail, and the median and P95 response time (95% of requests are faster than that), for the last hour up to 30 days |
| “Events” | What happened and who did it, such as a server that crashed, an AI tool that switched branches, or a domain or port forward that was changed |
| “Caddy messages” | Messages from Caddy itself. Useful when a domain can't be opened |

- **Only what you open through a domain is recorded.** Usual ports such as `http://localhost:3000` have no requests or statistics.
- **Headers and contents are not recorded**, except the browser, the referring page and the type of the response, so cookies and sign-in tokens don't end up in the files, unless you [record the full content](#seeing-the-full-content-of-requests). Addresses are recorded as they are, including what comes after `?`.
- **Responses from projects have a new header**, `X-DevDomain-Served`. In the browser's developer tools it shows which port and branch answered.

![Statistics: the number of requests, the error rate, response times, and how they changed over time](images/stats.en.webp)

**Filtering and clearing**

- **Filter**: click the filter icon next to the search box to choose the status, method and time, or just search. The conditions you chose are listed below and can be removed one by one. The latest 500 are listed first, and “Load more” goes further back. Below the list you see how many there are in total.
- **Clear**: click “Clear” to choose the domain, time and status. You see how many entries will be deleted first. This can't be undone. The statistics don't change.

**Exporting**

Click “Export” and choose the format, domain, time and status code. The filters on the page are filled in for you, and you see how many entries the file will have. Passwords, tokens and personal data are masked first. You can keep using other pages while it exports. To stop it, click “Cancel” in the bottom right corner.

| Format | `--format` | For |
|---|---|---|
| Excel | `xlsx` | Excel and Google Sheets. Dates and column widths are already set, and the headings use the language of the page |
| CSV | `csv` | Other spreadsheets and databases |
| Combined | `combined` | The format of Apache and nginx, which tools such as GoAccess read. With the domain first, it's `vcombined` |
| Common | `common` | Older tools |
| W3C | `w3c` | Tools that read IIS logs |
| JSON Lines | `jsonl` | Your own programs. It has the most fields |
| HAR | `har` | Can be imported into a browser's developer tools. When exported from the page, requests [recorded in full](#seeing-the-full-content-of-requests) include headers and body. The command doesn't include them |
| ECS | `ecs` | Elasticsearch and Kibana |
| OTLP | `otlp` | OpenTelemetry Collector |
| syslog | `syslog` | Tools that collect system logs. Only for events and Caddy messages |

Statistics can be exported as Excel, CSV or JSON Lines.

With commands, write the file to save to after `-o`:

```powershell
.\devdomain logs export shop --since 1h -o shop.log
.\devdomain logs export --format xlsx --status 5xx --method POST -o errors.xlsx
.\devdomain events export -o events.csv
.\devdomain stats export --since 7d --format xlsx -o stats.xlsx
```

Without `--format`, requests are exported as Combined. `--raw` turns masking off, so check the file before you give it to anyone. Don't use `>` to save, because Windows PowerShell changes the encoding.

**Prometheus**

Read `http://localhost:8900/metrics` for the number, duration and size of requests of each domain. It only answers requests from this computer, so a Prometheus running in a container can't read it. If the DevDomain page has a password, it [needs a token](#passwords-and-sign-in).

**How much to keep**

Change it under “Log files” in “Advanced” of “Settings”, or with a command such as `.\devdomain settings statsDays=60`:

| Name | Default | Description |
|---|---|---|
| `logMaxSize` | `5MB` | The largest size of the files for requests and Caddy messages. A new file starts when it's full |
| `logKeep` | `3` | How many old files to keep. `0` keeps them forever |
| `historyKeep` | `50` | How many changes to keep in the history. `0` keeps them forever |
| `statsDays` | `30` | How many days of statistics to keep, up to 365 |
| `statsPaths` | `100` | The most paths per domain in the statistics, up to 500 |
| `eventMaxSize` | `1MB` | The largest size of the event file |
| `eventKeep` | `3` | How many old event files to keep. `0` keeps them forever |

Changing `logMaxSize` or `logKeep` restarts Caddy once, which interrupts your sites for less than a second.

“Log files” also sets how many runs of each server log to keep and how large each can get, 5 runs and 5 MB by default.

Events of servers and projects are stored separately by `devdomain-host`. Their limits are `eventSize` and `eventKeep` in `host\projects.json`, also `1MB` and `3` by default. `-1` keeps them forever. Run `.\devdomain down` before you change them.

## Storage

“Storage” in “Settings” at the bottom left shows how much space each kind of data uses, how far back it goes and how long it's kept, with the largest first. Click how long it's kept to go straight to that setting. It covers recorded content, requests, Caddy messages, server logs, mail, events, history, load test results and statistics.

- **Clear**: choose older than 1, 7 or 30 days, or all. It says how much will be deleted before you click “Delete”. Logs of running servers and your current settings aren't touched.
- **Keep forever**: most of this data can be kept forever. It keeps using disk space, so come back here to clear it.
- **When less than 5 GB is free**, every page shows a warning at the top with what uses the most, and you can clear it right there. Change the size on the same page, where `0` means no warning, or with `.\devdomain settings diskWarn=10GB`.

On Windows and macOS, containers keep their data in a virtual disk. DevDomain reuses the space you clear there, so the free space on your computer doesn't grow right away. When your computer itself is short of space, clear “Server log” first, which frees it at once.

## Port forwarding

![A forward to a database: how many connections are open, whether the target works, and who connected recently](images/ports.en.webp)

Connect a port on this computer to somewhere else. It works for databases, Redis, MQTT and other things that aren't websites, over TCP and UDP.

For example, the database of your test environment is at `db.internal:5432`. Click “Port forwarding” at the bottom left, then “Add”. Enter `5433` as “Port on this computer” and `db.internal:5432` as “Target”. Your tools and programs then just connect to `localhost:5433`.

- **You can save several entries for the same port**, such as a test and a production database that both use `5433`. Only one can be open at a time. Click “Resume” on another one and you're asked whether to switch to it.
- **With two or more targets**, the next one is used if one can't be reached. Load balancing, weights, order and turning one off work like [the targets of a domain](#several-targets).
- **Open an entry** to see whether its targets can be reached, how many connections there are, who connected recently and why the connections ended.
- **If the port is taken**, you're told which program has it. It connects by itself once the port is free.

“Advanced” has a few more options:

| What you want | What to change |
|---|---|
| A cloud database only accepts encrypted connections | “Connect to the target with TLS”. For PostgreSQL, choose “The PostgreSQL way” |
| Programs should connect with encryption, such as `rediss://` | “Accept TLS”. It uses DevDomain's certificate |
| The target is inside a company network and you have to sign in to a host first | Enter `me@bastion.example.com` in “Through an SSH host”. It uses this computer's `ssh` and keys, and reconnects by itself |
| Try out a slow network | “Simulated delay”, such as 200 milliseconds |
| Only let some sources connect | “Allowed source IPs” |
| The target needs to know the real source | “Tell the target the real source” (PROXY protocol) |

Pausing all domains doesn't affect port forwarding.

## Mail

![Received messages on the left, the selected message on the right](images/mail.en.webp)

Mail your app sends during development, such as sign-up or password reset messages, stays on this computer and is never really sent.

Click “Mail” at the bottom left, then “Start receiving mail”. Change your app's mail settings to this. No username or password is needed:

```
SMTP_HOST=localhost
SMTP_PORT=1025
```

- **You can see the web page, the plain text and the source** of each message, download attachments and follow links. External images are only loaded when you click “Load images”.
- **If the app runs in a container**, it can't use `localhost`. The address to use is shown in the “Settings” of “Mail”.
- **If the app refuses to send without encryption**, or complains about the certificate, check “Allow encryption (STARTTLS)” in “Settings”. It's off by default.
- By default the newest 200 messages are kept and there are no notifications. You can change both in “Settings”, and choose “Keep forever” for the messages.

## Notifications

When a server stops on its own in the background, DevDomain can send a message to Slack, Microsoft Teams, Discord or an address of your own. This is off by default.

1. Get an address first:
   - Slack: create an app at [api.slack.com/apps](https://api.slack.com/apps) and turn on Incoming Webhooks.
   - Microsoft Teams: look for Send webhook alerts to a channel in Workflows. The older Office 365 connectors were retired in May 2026 and don't work.
   - Discord: create a webhook under Integrations in the channel's settings.
2. In “Settings”, open “Notifications”, choose where to send them, paste the address and click “Send a test”.
3. When the test arrives, click “Save”.

You are notified when “A server stopped on its own”, “A server didn't start”, “Caddy stopped” or “Low disk space”. If you set up notifications in 0.27 or earlier, turn on “Low disk space” yourself. For domains with several targets you can add “A target is failing” and “A target recovered”. Messages are sent within about 5 seconds.

| Name | Default | Description |
|---|---|---|
| `alertTo` | Empty | `slack`, `teams`, `discord` or `json` (your own address) |
| `alertUrl` | Empty | The address. It must use `https`. Only `localhost` can use `http` |
| `alertOn` | `crash,fail,caddy` | What to notify about. You can add `down` and `up` |
| `alertGroup` | `5m` | Repeats within this time are combined into one message, up to `24h`. `0s` sends every one |
| `alertTries` | `5` | Attempts when a message can't be sent, up to 10. If all fail, it's written to “Events” |

Commands work too, such as `.\devdomain settings alertGroup=10m`.

Your own address receives a body like this. The headers also contain `ce-id`, `ce-type`, `ce-source` and `ce-time` from [CloudEvents](https://cloudevents.io/):

```json
{
  "text": "shop api stopped on its own (exit code 1)",
  "events": [
    {"at": "2026-12-30T10:20:30+08:00", "kind": "crash", "text": "shop api stopped on its own (exit code 1)", "count": 1, "project": "k3f9"}
  ]
}
```

Things that happen while DevDomain is stopped aren't sent later. If you go online through a proxy, `DEVDOMAIN_PROXY` is used.

## Viewing on a phone

Choose “View on phone” in “More actions” of a project or a domain, or on the page of a container. Pick how long it stays on, and scan the QR code with your phone. The phone has to be on the same network as this computer.

- **Front end and back end are shared together**: `localhost:5000` and `https://api.shop.localhost` in the page become addresses the phone can reach. Signing in and hot reload work.
- **Nobody sees it without the link**: the address contains a part that can't be guessed. Others on the network who find the port can't even tell which project it is.
- **It turns off by itself**: after 1 hour by default and 24 hours at most, or when you click “Stop sharing”. Phones that are connected are cut off at once. After a restart of the computer or an update of DevDomain, you have to share again.
- **Up to 30 domains at once, and 200 devices remembered per link**: these limits are `shareDomains` and `shareDevices` in `host\projects.json`. Run `.\devdomain down` before you change them.
- **It is only open on the network you choose**: if a VPN is connected too, it isn't opened there.

The first time, the system may ask whether `devdomain-host` can accept connections. Allow it. On a company computer, ask the people who manage it first.

The phone uses http, so features that need https, such as the camera, location and service workers, don't work. Sign-in services usually only know registered addresses, so signing in from the phone may fail.

If you share a single domain and its page uses other domains, share them together with a command:

```powershell
.\devdomain share shop.test api.test
```

## Passwords and sign-in

**A password for the DevDomain page**

Set it in “Settings” → “Password”. There is none by default. With a password, you have to sign in to open the page, and again after 7 days. Commands don't need it.

- If you forget it, run `.\devdomain password` to get a new one. If you only use `docker run`, run `docker exec devdomain devdomain password`.
- After several wrong passwords in a row you have to wait longer each time, up to 1 minute.
- AI tools and Prometheus don't sign in. They use a token. Click “Create token” and the page shows how to connect each tool. For Prometheus, add `authorization: { credentials: dd_… }` to its settings. A token can only look up projects, start and stop servers, and read statistics. It can't change settings.

**Signing in before a website opens**

Under “Sign in” in the “Advanced” settings of a domain, use a username and password, or ask a sign-in service first. Every request is asked about, and only goes through if the service answers 2xx.

| Field | [Authelia](https://www.authelia.com/integration/proxies/caddy/) | [oauth2-proxy](https://oauth2-proxy.github.io/oauth2-proxy/configuration/integrations/caddy/) |
|---|---|---|
| Sign-in service | `http://localhost:9091/api/authz/forward-auth` | `http://localhost:4180/oauth2/auth` |
| Headers passed to the target | `Remote-User`, `Remote-Email` | `X-Auth-Request-User`, `X-Auth-Request-Email` |
| Paths that skip sign-in | Leave empty | `/oauth2/*` |
| Where to go when not signed in | Leave empty | `/oauth2/sign_in?rd={url}` |

For oauth2-proxy, also add a path rule that leads `/oauth2` to `localhost:4180`. The headers name the person the service recognized. Any the browser sends itself are removed first. If the service doesn't respond, nothing goes through.

## Certificates

**Signing one for another program**

For databases, message queues and other programs that handle TLS themselves, enter the names at the bottom of “Settings” → “Certificate” and click “Sign and download”. The zip contains the certificate, the private key and the root certificate. Once this computer trusts the DevDomain certificate, it also trusts this one.

Only domains ending in `.localhost`, `.test`, `.internal` or `.home.arpa` and the IP addresses of this computer can be signed. You get the private key only once. If you lose it, sign another one.

**Using your own certificate**

In the settings of a domain, click “Use my own certificate” in “Connections” under “Advanced” and choose the files with the certificate and the private key, or paste them. They have to be in PEM format and include the domain. When 14 days are left, “Overview” and the settings of the domain remind you.

## Load testing

![The result of a load test: requests per second, average, P95 and error rate compared with the last run, and how response times are spread](images/bench.en.webp)

To see how much faster a change made your code, or whether it copes with several people at once, open “Load test” in a project or domain, enter a path and start.

- **You can see** the requests per second, the average, the P95, the share of failed requests and how the response times are spread.
- **Click again after a change** to compare with the last test done the same way. It says how much faster or slower it is. You can also choose another test to compare with. Less than 10% counts as “About the same”, because two tests of the same code always differ a little.
- **“Connections at once”** each wait for a response before sending the next request. “Fixed requests per second” in “Requests” under “Advanced” doesn't wait, so time when the server is stuck is counted too. It also says how many requests couldn't be sent in time.
- **You can only test your own domains.** Domains that lead to public websites or need a user name and password can't be tested, and neither can servers that aren't running. The reason is shown.
- **It leaves nothing behind**: the requests aren't written to “Activity” or its statistics, they aren't kept by “Record full content”, and “Mirrored requests” doesn't send another copy.
- **Methods other than GET are really sent.** A POST, for example, adds many entries.

The test and your server run on the same computer. The numbers are good for comparing, but they don't show what a production server can handle. There is also a command. Without a domain, it lists recent tests:

```
.\devdomain bench shop /api/orders -c 10 -t 10s
```

`-n 200` stops after 200 requests, `-r 100` sends a fixed number per second, and `-X POST --data '{"name":"apple"}'` changes the method and sends content.

Change the limits in “Advanced” of “Settings”, or with a command such as `.\devdomain settings benchClients=100`:

| Name | Default | Description |
|---|---|---|
| `benchClients` | `50` | The most connections at once, up to 500 |
| `benchTime` | `1m` | The longest test. Leave it empty for no limit, and the test runs until you stop it |
| `benchTimeout` | `10s` | The longest wait for one response, up to `5m` |
| `benchKeep` | `10` | How many recent tests to keep per domain. `0` keeps them forever |

## Two versions

| | With the web page | Command line only |
|---|---|---|
| Start | `.\devdomain up` | `.\devdomain up --cmd` |
| Use | Web page and commands | Commands only |
| Activity | All four tabs | With commands. It has no events for Caddy starting and stopping, and no `/metrics` |
| Notifications | Yes | No |
| Memory | About 20 MB | About 17 MB |

Memory was measured with Podman on Windows, with no connections. `devdomain-host` uses about 20 MB more on your computer, plus about 11 MB for each server started from it. Both versions use the same settings, and you can switch at any time.

The command line version can't record the full content of requests, and [mock responses, the simulated network and the rest](#mock-responses-a-simulated-network-and-more) have no effect. The settings are kept and work again in the version with the web page. `.\devdomain check` lists them.

## Commands

```powershell
.\devdomain up                         # Start
.\devdomain down                       # Close. Settings are kept
.\devdomain open                       # Open the DevDomain page
.\devdomain trust                      # Make this computer trust the certificate
.\devdomain add shop 5173              # Add a domain
.\devdomain rule shop /api 5000        # Send /api to another server
.\devdomain rule shop /api 5001 --when "header X-Version is 2" # With a condition. Add --rewrite /v2 to change the path
.\devdomain target shop                # Show how each target is doing
.\devdomain target shop 5174 off       # Stop using one for now. on uses it again, a number sets its weight
.\devdomain list                       # List domains and whether their targets can be reached
.\devdomain pause shop                 # Pause a domain, or all of them without a name
.\devdomain start shop                 # Resume it
.\devdomain edit shop                  # List what can be changed for this domain
.\devdomain edit shop compress=off     # Change it
.\devdomain save shop                  # Save the domain of shop so it can be changed with edit
.\devdomain logs shop -f               # Keep watching requests
.\devdomain logs export shop -o a.log  # Export requests. See “Activity” for formats and filters
.\devdomain stats shop                 # Requests, errors and speed, or all domains without a name
.\devdomain events -f                  # Keep watching what happens and who does it
.\devdomain port                       # List port forwards
.\devdomain port add 5433 db.internal:5432  # localhost:5433 now leads to db.internal:5432
.\devdomain port show 5433             # Show whether the targets can be reached and recent connections
.\devdomain port edit 5433             # List what can be changed for this port forward
.\devdomain port pause 5433            # Pause it. start resumes it, rm removes it
.\devdomain mail on                    # Start receiving mail. off stops
.\devdomain mail                       # List received mail
.\devdomain mail show 12               # Read message 12. --raw shows the source
.\devdomain bench shop /api -c 10 -t 10s  # Load test: requests per second and response time, compared with last time
.\devdomain server                     # List automatically connected projects
.\devdomain server start shop          # Start and wait until it's ready. Prints the reason if it fails
.\devdomain server start shop fix-cart # Start the fix-cart branch. --use also switches to it
.\devdomain server stop shop           # Stop
.\devdomain server stop --all          # Stop everything started from DevDomain
.\devdomain server restart shop        # Restart
.\devdomain server logs shop -f        # Keep watching the server's output
.\devdomain server use shop fix-cart   # Switch to fix-cart, or to the main folder without a branch
.\devdomain server add C:\work\shop    # Add a folder to the list so it can be started from DevDomain
.\devdomain server edit shop           # List what can be changed for this project
.\devdomain server edit shop wake=on idle=30m # Start when the URL is opened, stop after 30 minutes without use
.\devdomain server rm shop             # Remove a project that isn't running from the list
.\devdomain group                      # List groups and their start order
.\devdomain group start my-site        # Start a group in order. stop stops it
.\devdomain group set my-site container:db api.shop shop # One argument per step, commas within a step. Put container: before a compose project or container. rm deletes it
.\devdomain container                  # List containers
.\devdomain container start shop-db    # Start a container. stop, restart and logs work too. rm deletes a stopped one
.\devdomain container add .\Dockerfile name=shop-web port=3000 # Create from a compose file or Dockerfile. build rebuilds it
.\devdomain run npm run dev            # Start in this terminal and connect it to its project
.\devdomain check                      # Check every target and explain how to fix it
.\devdomain history                    # Change history
.\devdomain restore 2                  # Go back to entry 2
.\devdomain share shop                 # View on a phone, prints a QR code. --for 30m changes the time
.\devdomain share off                  # Stop sharing. Without a name, everything
.\devdomain password                   # Reset the password of the DevDomain page. off removes it, token is for AI tools
.\devdomain cert new db.test -o db.pem # Sign a certificate for another program
.\devdomain upgrade                    # Update DevDomain. --check only looks for a new version
.\devdomain doctor                     # Check for problems and explain how to fix them
.\devdomain help                       # All commands
```

Add `--only api` to `start`, `stop`, `restart`, `logs` or `rm` of `server` to handle just one server.

`custom` takes Caddyfile syntax. If there are many lines, send them from a file:

```powershell
Get-Content extra.txt | .\devdomain edit shop custom=-
```

## Updating

DevDomain checks once a day for new versions of itself and of Caddy. When there is one, every page says so at the top. It only switches when you click “Update”. Versions, what changed and how often to check are under “Version” in “Settings”.

**DevDomain**

- “Update” asks first and lists the servers that will restart. Domains are interrupted for a few seconds, and servers started from DevDomain start again by themselves. You can also update from the menu of the tray icon, or with `.\devdomain upgrade`.
- New versions are downloaded in the background first. To turn that off, clear “Download new versions automatically”.
- Your settings and the list of projects are backed up to `host\update` before switching. If the new version doesn't start, the old one comes back automatically.
- A folder cloned with git doesn't update itself. Use `git pull`.

**Caddy**

- The first start uses the latest stable version at that time. The commands are `.\devdomain update` and `.\devdomain update apply`.
- Before updating, the download is checked against the official checksum, and your current settings are tested with the new version. If the new version doesn't start, the old one comes back automatically.

## Changing ports and other environment settings

If 80, 443 or 8900 is used by another program, copy `.env.example` to `.env`, change the values, and run `.\devdomain up` again.

| Name | Default | Description |
|---|---|---|
| `DEVDOMAIN_HTTP_PORT` | `80` | The http port |
| `DEVDOMAIN_HTTPS_PORT` | `443` | The https port. If you change it, addresses need the port, such as `https://shop.localhost:8443` |
| `DEVDOMAIN_UI_PORT` | `8900` | The port of the DevDomain page |
| `DEVDOMAIN_HOST_PORT` | `8901` | The port of `devdomain-host`, the program that runs on your computer and recognizes the servers you start |
| `DEVDOMAIN_HOST` | Detected | The address the container uses to reach this computer |
| `DEVDOMAIN_LANG` | Same as the system | The language of commands and the installer, such as `zh-TW` or `en`. The language of the DevDomain page is chosen there |
| `DEVDOMAIN_PROXY` | None | The proxy for downloading Caddy and new versions of DevDomain |
| `DEVDOMAIN_IMAGE` | `ghcr.io/mukula1221/devdomain` | Where to download the image from, such as your company's own registry. The version is added to it |
| `DEVDOMAIN_MCP_WAIT` | `90s` | How long to wait when an AI tool starts a server before answering that it's still starting |
| `DEVDOMAIN_MCP_MAX_TEXT` | `20000` | The most characters an AI tool gets at once from logs, requests and events |
| `DEVDOMAIN_SITES_MAX` | `500` | The most folders listed from the sites folder on the domains page |
| `DEVDOMAIN_SITES_DEPTH` | `3` | How many levels deep the sites folder is searched. `3` means up to the third level |
| `DEVDOMAIN_REACH_TTL` | `4s` | How long the result of whether a domain can be reached is kept before checking again. From `1s` to `1m` |

If both Docker and Podman are installed, choose one with the environment variable `DEVDOMAIN_ENGINE`.

## Where data is stored

| Data | Location |
|---|---|
| Settings, change history, certificate, downloaded Caddy, requests, recorded content, statistics, events of domains | A Docker or Podman volume called `devdomain_data` |
| Folders to open without `devdomain-host` | `sites` in the DevDomain folder |
| `devdomain-host`, project settings, server logs, events of servers, received mail | `host` in the DevDomain folder |
| Backups and the log of an update | `host\update` in the DevDomain folder |

**The volume contains the private key of the root certificate.** Anyone who has it can fake websites that your computer trusts. Recorded content is in there too, and may include passwords and cookies. Never give the volume to anyone. Files from “Export settings” can be shared. They don't contain the private key, sign-in passwords, tokens in headers, folder locations or “Address for reaching this computer”. Caddyfile directives you wrote yourself are exported as they are, so remove any passwords from them first. Tokens in headers are recognized by their name and content, such as `X-Auth`. Ones that aren't recognized are exported as they are. Targets and SSH hosts of port forwards are exported too, so remove any that others shouldn't know about.

To back up, or move to another computer:

```powershell
.\devdomain export backup.json
.\devdomain import backup.json        # Replace everything
.\devdomain import --add backup.json  # Only add what you don't have
```

If you already have an nginx or Caddy configuration file, you don't need to enter everything again. Click “Import settings” under “Backup” in “Settings”, or run:

```powershell
.\devdomain import --from nginx C:\work\shop\nginx.conf
.\devdomain import --from caddy C:\work\shop\Caddyfile
```

It first lists the domains it found, where each one leads, and which lines weren't added. Nothing is added until you confirm. Real domains such as `shop.example.com` become `shop.localhost`, and you can change that. Domains that lead to a folder or need a password are paused at first.

On another computer, sign-in passwords and tokens in headers have to be entered again. Domains that are missing them are paused until you fill them in under “Settings” and resume them. Domains that lead to a project need the project to be chosen again. Port forwards are paused too. Check where they lead, then click “Resume”. “Address for reaching this computer” is never changed by an imported file.

## Uninstalling

1. On the “Containers” page, delete the containers you created from DevDomain and no longer need. To delete their data too, select their volumes when you delete them. This is your data, so uninstalling DevDomain leaves it alone.
2. Make sure Docker or Podman is running, then uninstall.

   - **Windows**: double-click `uninstall.cmd`.
   - **macOS and Linux**: run `./devdomain.sh uninstall`.

   It asks first. Type `y`. Windows then asks whether to delete the certificate. Click “Yes”. Otherwise it stops there, and you can run it again.

3. Delete the DevDomain folder. Files you put in `sites` are in there too, so move the ones you want to keep first.
4. If you connected an AI tool, remove `devdomain` from that tool. For Claude Code, run `claude mcp remove --scope user devdomain`.

| Removed | Kept |
|---|---|
| Settings, change history, requests, recorded content, statistics and the certificate | Files in your projects, including a `.env` copied to a new branch and the packages installed there |
| The list of projects, server logs and received mail | Containers created from DevDomain, with their images and volumes |
| The container and image of DevDomain | Files you exported or downloaded |
| The Start menu shortcut, opening at Windows sign-in, and the `devdomain` command | Lines you added to the hosts file |
| This computer's trust in the certificate | A certificate you imported into Firefox yourself. Its name starts with `DevDomain Local CA` |

If you use [only the container](#only-the-container), there is no uninstaller. Run these three lines:

```sh
docker rm -f devdomain
docker volume rm devdomain_data
docker rmi ghcr.io/mukula1221/devdomain
```

## Questions

**I still get a certificate warning.** Close all browser windows and open the browser again. Firefox uses the system's certificates from version 120 on ([details](https://support.mozilla.org/en-US/kb/automatically-trust-third-party-certificates)).

**Can I use it on a work computer?** Trusting the certificate adds a root certificate to your account. Your company may monitor or forbid this, so check the policy first. DevDomain also works without trusting it, but the browser shows a warning.

**Switching branches says the port is in use.** If a server only listens on `127.0.0.1`, DevDomain can't take its port over until that server is stopped. “Stop the other server” is on both “Overview” and “Status”.

**“Start” says packages aren't installed.** A new worktree has no `node_modules`. Run the command shown once in that folder, then click “Try again”. To have it done for you, select “Install when missing” in the project's “Settings”. [More about this](#preparing-new-branches).

**“Start” asks for a certain version.** This computer doesn't have the SDK or Node version the project needs. Install it as described, then click “Try again”. To try it with the version you have, start it with `devdomain run`, or change `.nvmrc` or `global.json` to a version you have.

**After starting from DevDomain, Visual Studio says the port is in use.** DevDomain is holding the usual port. Click “Stop” first, then start the project in Visual Studio.

**It hangs while starting, and the log stops at a question.** For commands that ask questions in the terminal, use `devdomain run`.

**Signing in doesn't work at a branch's address.** Sign-in services usually only accept registered addresses. Click “Use this branch” for that branch first, then sign in at the usual address.

**A command-line tool that signs in through the browser fails or keeps waiting.** Some tools accept only one connection, and if signing in takes longer than 3 seconds, DevDomain connects first. Run `.\devdomain down`, change `"askAfter": "3s"` to `"askAfter": "1m"` in `host\projects.json`, then run `.\devdomain up`.

**My servers stopped when I closed DevDomain.** Close it with `.\devdomain down`. If you end `devdomain-host` from Task Manager, some servers stop because their connection breaks suddenly.

**Can my own domain end in something other than `.localhost`?** Yes, for example `shop.test`. You have to add it to the hosts file yourself, which needs administrator rights. The command to copy is shown where you enter the domain.

**Safari doesn't open `.localhost`.** Safari before macOS 26 may not recognize it ([WebKit discussion](https://bugs.webkit.org/show_bug.cgi?id=160504)). Add a line `127.0.0.1 shop.localhost` to `/etc/hosts`, or use Chrome or Firefox.

**`curl` shows an error.** The `curl` built into Windows checks whether certificates have been revoked, which can't be looked up for a self-signed one. Add `--ssl-no-revoke`.

**After restarting the computer, domains don't open and the icon is gone.** Open Docker or Podman first (for Podman, `podman machine start`), then open DevDomain from the Start menu or run `.\devdomain up`. Your settings and certificate are still there. Start your servers again, or turn on [bringing back the last servers](#bringing-back-the-last-servers). You can also have DevDomain open when you sign in to Windows there.

**A Node program can't find `api.localhost`.** Browsers know `.localhost`, but Windows doesn't. For a Node program on Windows to reach a local domain, add a line `127.0.0.1 api.localhost` to the hosts file, which needs administrator rights. It's simpler to have the program use `http://localhost:5000`.

**A Node program gets a certificate error for a local domain.** Older Node versions don't use the system's certificates. Start it with `--use-system-ca`.

**The first connection from a .NET program or PowerShell to `localhost` takes about 20 seconds.** When WSL uses the mirrored network mode, Windows can't reach a container over IPv6 (`::1`), and it takes that long before IPv4 is tried ([a WSL developer's explanation](https://github.com/microsoft/WSL/issues/10803#issuecomment-1883712221)). This isn't only DevDomain. Other containers, such as a database, are the same. Write `127.0.0.1` in the address instead and there is no wait, for example `http://127.0.0.1:8900`. If a .NET program needs a domain such as `https://shop.localhost`, set the environment variable `DOTNET_SYSTEM_NET_DISABLEIPV6` to `1` before running it. It then can't reach servers that only listen on `::1`, which Vite often does. .NET 10 and older don't know `.localhost`, so change the hosts file first, as described for Node above. Browsers are only 0.3 seconds slower, and only on the first connection.

**The server says it doesn't know this domain.** For a domain you added yourself, open “Settings”, then “Advanced”, and under “Connections” change “Host sent to the target” to “Use the target address”.

**The target is another container.** Put both containers on the same network and enter `container-name:port` as the target.

**My app can't send mail.** First check that “Mail” says “Receiving mail”. If the app complains about the certificate, turn off “Allow encryption (STARTTLS)” in the “Settings” of “Mail”.

**Port forwarding says this computer doesn't know the SSH host yet.** The page shows an `ssh` command. Run it once in a terminal, make sure it's the right host, then click “Try again”. Only keys work for signing in, not passwords.

**Can I connect from my phone?** Yes, see [Viewing on a phone](#viewing-on-a-phone). Otherwise all ports are only open to this computer.

**The QR code doesn't open on my phone.** First check that the phone uses the same Wi-Fi, not mobile data or a guest network. Then check whether a firewall blocks `devdomain-host`. If the computer has several networks, try another one under “Network”.

## Development

The folder layout and how to run the tests are in the [Chinese README](../README.md#開發). The source text in the code, comments and design documents are in Traditional Chinese.

- Everything that's checked on GitHub is in [ci.yml](../.github/workflows/ci.yml) and [mac.yml](../.github/workflows/mac.yml): unit tests on Linux, Windows and macOS, and end-to-end tests against a real container.
- [CONTRIBUTING.md](../CONTRIBUTING.md) explains translations in English.
- [CHANGELOG.md](../CHANGELOG.md) lists what changed in each version (in Chinese).
- [SECURITY.md](../SECURITY.md) explains how to report a security problem.
