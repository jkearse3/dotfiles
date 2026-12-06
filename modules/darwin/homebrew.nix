_: {
  homebrew = {
    enable = true;
    onActivation = {
      autoUpdate = false;
      upgrade = false;
      cleanup = "none";
    };
    casks = [
      "1password"
      "chatgpt"
      "claude"
      "docker-desktop"
      "firefox"
      "font-jetbrains-mono-nerd-font"
      "ghostty"
      "google-chrome"
      "anomalyco/tap/hex"
      "notion"
      # Rex updates itself; modules/home/terminal/rex manages its config.
      "rex-app"
      "slack"
      "spotify"
      "stats"
      "tailscale-app"
      "zed"
    ];
  };
}
