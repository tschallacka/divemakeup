{
  description = "Dive Makeup: real-time visual desktop tutor and AI computer-use companion";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs =
    { self, nixpkgs }:
    let
      version = "0.7.9";
      systems = [
        "aarch64-darwin"
        "x86_64-linux"
        "aarch64-linux"
      ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});

      # go.mod pins `go 1.27.5` and the Makefile builds with GOTOOLCHAIN=local,
      # so the toolchain must be at least that. nixpkgs ships 1.27.4 for now.
      goFor =
        pkgs:
        if pkgs.lib.versionAtLeast pkgs.go_1_27.version "1.27.5" then
          pkgs.go_1_27
        else
          pkgs.go_1_27.overrideAttrs (_: rec {
            version = "1.27.5";
            src = pkgs.fetchurl {
              url = "https://go.dev/dl/go${version}.src.tar.gz";
              hash = "sha256-cri6xmlmaxpycG8HA7q/iTbzFhg6/UzcR5rbKlmzR3k=";
            };
          });

      # The binaries are CGO_ENABLED=0 and dlopen these through purego on Linux.
      # macOS needs nothing extra: it loads system frameworks only.
      runtimeLibsFor =
        pkgs:
        pkgs.lib.optionals pkgs.stdenv.hostPlatform.isLinux (
          with pkgs;
          [
            gtk4
            gtk3
            gtk4-layer-shell
            libepoxy
            cairo
            harfbuzz
            fontconfig
            vulkan-loader
            libGL
            libsecret
            libnotify
            libayatana-appindicator
            alsa-lib
            libpulseaudio
            libx11
            libxrandr
            libxtst
          ]
        );

      binaries = [
        "dive"
        "dive-broker"
        "dive-approval"
        "dive-supervisor"
        "dive-runtime"
        "dive-mcp"
        "dive-launcher"
      ];
    in
    {
      packages = forAllSystems (
        pkgs:
        let
          go = goFor pkgs;
          runtimeLibs = runtimeLibsFor pkgs;
          buildGoModule = pkgs.buildGoModule.override { inherit go; };
        in
        {
          default = buildGoModule {
            pname = "divemakeup";
            inherit version;
            src = self;
            vendorHash = "sha256-RJC2zmlkd/7yWlLfYwXGwddT4PfTewGg5GO25TC7gpo=";

            env.CGO_ENABLED = "0";
            subPackages = map (b: "cmd/${b}") binaries;
            ldflags = [
              "-s"
              "-w"
              "-X github.com/web-casa/divemakeup/internal/launcher.Version=${version}"
              "-X github.com/web-casa/divemakeup/internal/ui.AppVersion=${version}"
            ];

            # The suites need a display, screen-recording and microphone permissions.
            doCheck = false;

            nativeBuildInputs = [ pkgs.makeWrapper ];

            # The launcher only trusts regular-file siblings in its own directory,
            # so all seven binaries stay together and bin/ gets a wrapper, not symlinks.
            postInstall = ''
              mkdir -p $out/libexec/divemakeup
              mv $out/bin/* $out/libexec/divemakeup/
              makeWrapper $out/libexec/divemakeup/dive-launcher $out/bin/divemakeup \
                ${pkgs.lib.optionalString (
                  runtimeLibs != [ ]
                ) "--prefix LD_LIBRARY_PATH : ${pkgs.lib.makeLibraryPath runtimeLibs}"}
            '';

            meta = {
              description = "Real-time visual desktop tutor and AI computer-use companion";
              homepage = "https://dive.makeup";
              mainProgram = "divemakeup";
              platforms = systems;
            };
          };
        }
      );

      apps = forAllSystems (pkgs: {
        default = {
          type = "app";
          program = "${self.packages.${pkgs.stdenv.hostPlatform.system}.default}/bin/divemakeup";
        };
      });

      devShells = forAllSystems (
        pkgs:
        let
          runtimeLibs = runtimeLibsFor pkgs;
        in
        {
          default = pkgs.mkShell {
            packages = [
              (goFor pkgs)
              pkgs.gopls
              pkgs.gnumake
            ];
            GOTOOLCHAIN = "local";
            CGO_ENABLED = "0";
            shellHook = pkgs.lib.optionalString (runtimeLibs != [ ]) ''
              export LD_LIBRARY_PATH=${pkgs.lib.makeLibraryPath runtimeLibs}''${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}
            '';
          };
        }
      );

      formatter = forAllSystems (pkgs: pkgs.nixfmt);
    };
}
