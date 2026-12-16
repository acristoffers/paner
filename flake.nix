{
  description = "Runs the shell steps described in YAML files, in a terminal UI inspired by lazygit";

  inputs =
    {
      nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";

      flake-utils.url = "github:numtide/flake-utils";

      gitignore.url = "github:hercules-ci/gitignore.nix";
      gitignore.inputs.nixpkgs.follows = "nixpkgs";
    };

  outputs = inputs:
    let
      inherit (inputs) nixpkgs gitignore flake-utils;
      inherit (gitignore.lib) gitignoreSource;
    in
    flake-utils.lib.eachDefaultSystem (system:
      let
        pkgs = import nixpkgs { inherit system; };
      in
      rec {
        formatter = pkgs.nixpkgs-fmt;
        packages.default = packages.paner;
        packages.paner = pkgs.buildGoModule {
          pname = "paner";
          version = pkgs.lib.strings.trim (builtins.readFile ./internal/version/version);
          src = gitignoreSource ./.;
          vendorHash = "sha256-IOnZhH8uEqvu6z/MMwUb2FAQx/2lRRq08NXXyACBbK0=";
          ldflags = [ "-s" "-w" ];
          # The engine tests run shell scripts and need a writable home.
          preCheck = ''
            export HOME=$TMPDIR
          '';
          postInstall = ''
            mkdir -p build
            $out/bin/docgen
            rm $out/bin/docgen
            mkdir -p $out/share
            cp -r build/share/man $out/share/man
            install -Dm644 build/share/bash/completions/paner.bash $out/share/bash-completion/completions/paner
            install -Dm644 build/share/fish/completions/paner.fish $out/share/fish/vendor_completions.d/paner.fish
            install -Dm644 build/share/zsh/completions/_paner $out/share/zsh/site-functions/_paner
          '';
        };
        apps = rec {
          paner = { type = "app"; program = "${packages.paner}/bin/paner"; };
          default = paner;
        };
        devShell = pkgs.mkShell {
          packages = with pkgs;[ go gopls git man busybox ];
        };
      }
    );
}
