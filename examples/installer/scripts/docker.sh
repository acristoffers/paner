#!/usr/bin/env bash
# Installs docker from its apt repository, and the NVIDIA runtime on machines that have it.
set -euo pipefail

if ! command -v docker &>/dev/null; then
  curl -fsSL https://download.docker.com/linux/ubuntu/gpg | sudo gpg --batch --yes --dearmor -o /usr/share/keyrings/docker-archive-keyring.gpg
  echo "deb [arch=$(dpkg --print-architecture) signed-by=/usr/share/keyrings/docker-archive-keyring.gpg] https://download.docker.com/linux/ubuntu $(lsb_release -cs) stable" |
    sudo dd status=none of=/etc/apt/sources.list.d/docker.list

  packages=(docker-ce docker-ce-cli containerd.io)
  if command -v nvidia-smi &>/dev/null; then
    curl -fsSL https://nvidia.github.io/libnvidia-container/gpgkey | sudo gpg --batch --yes --dearmor -o /usr/share/keyrings/nvidia-container-toolkit-keyring.gpg
    curl -fsSL https://nvidia.github.io/libnvidia-container/stable/deb/nvidia-container-toolkit.list |
      sed 's#deb https://#deb [signed-by=/usr/share/keyrings/nvidia-container-toolkit-keyring.gpg] https://#g' |
      sudo dd status=none of=/etc/apt/sources.list.d/nvidia-container-toolkit.list
    packages+=(nvidia-container-toolkit nvidia-settings)
  fi

  source "$PANER_PREAMBLE" # for all-installed
  if ! all-installed "${packages[@]}"; then
    sudo apt-get update
    sudo apt-get install -y "${packages[@]}"
  fi
  sudo usermod -aG docker "${USER}"
  sudo systemctl restart docker
  paner status note "log in again to use docker without sudo"
fi

if command -v nvidia-smi &>/dev/null; then
  sudo dd of=/etc/docker/daemon.json status=none <<JSON
{
  "default-runtime": "nvidia",
  "runtimes": {
    "nvidia": {
      "args": [],
      "path": "nvidia-container-runtime"
    }
  }
}
JSON
fi
