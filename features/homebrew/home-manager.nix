{
  # Mac apps come from casks, so Home Manager does not copy its own into
  # ~/Applications.
  targets.darwin.copyApps.enable = false;
}
