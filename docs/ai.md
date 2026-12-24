# AI assistants (MCP)

An assistant can inspect the project, check a server, plan, list releases, and ask to deploy or roll back. It cannot run commands of its own, and every deploy or rollback needs your approval.

Trust the config once, and again after it changes:

```sh
uploy trust
```

Connect Claude Code from your project folder:

```sh
claude mcp add uploy -- uploy mcp --config "$PWD/uploy.yaml"
```

For the Claude desktop app, add this to its MCP server settings, using your own paths:

```json
{"mcpServers": {"uploy": {"command": "/usr/local/bin/uploy", "args": ["mcp", "--config", "/path/to/project/uploy.yaml"]}}}
```

Then ask, for example, "plan a deploy to staging". When the assistant asks to deploy, run this in your own terminal:

```sh
uploy approve
```

You see the plan and type the target name. The approval works once, for 15 minutes, and only for that exact plan. `uploy log` shows what was asked, approved and done.

FTP, FTPS and cPanel targets need the password or token from `password_env`, `password_file` or the Keychain, because the assistant connection cannot prompt.

What this protects, and what it does not:

* It controls an assistant that can only use these MCP tools.
* An assistant that can also run shell commands on your computer runs as you. It could call `uploy deploy --yes` or imitate a terminal. Keep command approval switched on in that assistant.
* Text that looks like a secret is removed from replies and the log. This cannot recognise every secret.
* Planning never runs build commands. They run only when you approve.
