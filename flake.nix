{
  description = "tuimessenger: WhatsApp, Telegram, Slack, Instagram, Messenger and Signal in one terminal app (local bridges, no Matrix server)";

  # Pinned to a commit with libsignal-ffi 0.106.1, the version mautrix-signal v0.2611.0 is built against: move it
  # only together with mautrix-signal.
  inputs.nixpkgs.url = "github:NixOS/nixpkgs/619c39f6eac5d1ed6b8f073a9414baf7034b2356";

  outputs = { self, nixpkgs }:
    let
      # No x86_64-darwin: nixpkgs 26.11 dropped Intel macOS. Intel Macs use Homebrew or the release archives.
      systems = [ "x86_64-linux" "aarch64-linux" "aarch64-darwin" ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
      # VERSION is the last release (the release job checks the tag against it). Nix builds have no git metadata, so
      # the commit goes into the version the binary prints: "v0.1.0+2ad4414".
      version = nixpkgs.lib.fileContents ./VERSION;
      rev = self.shortRev or self.dirtyShortRev or "unknown";
    in
    {
      packages = forAllSystems (pkgs: rec {
        tuimessenger = pkgs.buildGoModule {
          pname = "tuimessenger";
          inherit version;
          src = self; # tracked files only
          vendorHash = "sha256-AYYKrgybup6+KOPqlwffimEYIZrPwvSiGD71Nlp1qZk="; # scripts/update-vendor-hash.sh after go.mod/go.sum change or a new import
          nativeBuildInputs = [ pkgs.pkg-config ];
          buildInputs = [ pkgs.libsignal-ffi pkgs.zlib ];
          subPackages = [ "cmd/tuimessenger" ];
          # goolm: pure-Go olm; sqlite_fts5: full-text search in the client database; signal: Signal connector (links libsignal_ffi).
          tags = [ "goolm" "sqlite_fts5" "signal" ];
          env.CGO_ENABLED = 1;
          env.CGO_LDFLAGS = "-L${pkgs.libsignal-ffi}/lib -L${pkgs.zlib}/lib";
          ldflags = [ "-s" "-w" "-X main.version=v${version}+${rev}" ];
          doCheck = false; # CI runs the tests
          meta = {
            description = "WhatsApp, Telegram, Slack, Instagram, Messenger and Signal in one terminal app";
            homepage = "https://github.com/whyyor/tuimessenger";
            license = pkgs.lib.licenses.agpl3Plus;
            mainProgram = "tuimessenger";
            platforms = systems;
          };
        };
        default = tuimessenger;
      });
    };
}
