#!/usr/bin/env bash
# Writes /blackbox/config/machine.json and urdf-config.yaml for this machine.
# A serial number can hold several machines: the one named by MACHINE_VIN is
# installed, or the only one, or the one the user chooses.
set -euo pipefail

MACHINE_DB="$PROJECT_PATH/config/machines.yml"
URDF_DB="$PROJECT_PATH/config/urdf.yml"

machines-with-serial-number() {
  yq -c --arg serial_number "$1" '[.[] | select(."serial-number" == $serial_number)]' "$MACHINE_DB"
}

if [[ "${IS_NVIDIA}" == "yes" ]]; then
  serial_number=$(sudo dmidecode -s system-serial-number)
elif [[ "${USE_MACHINE_DB:-false}" == "true" ]]; then
  serial_number="$(hostnamectl --json short | jq -r .MachineID)"
  if [[ "$(machines-with-serial-number "$serial_number" | jq length)" -eq 0 ]]; then
    serial_number="dev"
  fi
else
  serial_number="dev"
fi

matching_machines=$(machines-with-serial-number "$serial_number")
machine_count=$(echo "$matching_machines" | jq length)
if [[ "$machine_count" -eq 0 ]]; then
  paner status fail "Vehicle ${serial_number} not found in ${MACHINE_DB}"
  exit 0
elif [[ -n "${MACHINE_VIN:-}" ]]; then
  matching_machine=$(echo "$matching_machines" | jq -c --arg vin "$MACHINE_VIN" '.[] | select(.vin == $vin)')
  if [[ -z "$matching_machine" ]]; then
    paner status fail "VIN ${MACHINE_VIN} not found for vehicle ${serial_number}"
    exit 0
  fi
elif [[ "$machine_count" -eq 1 ]]; then
  matching_machine=$(echo "$matching_machines" | jq -c '.[0]')
else
  # The choice depends on the database: the script asks, through paner.
  readarray -t labels < <(echo "$matching_machines" | jq -r '.[] | "\(.comment) (\(.vin))"')
  label=$(paner prompt choose --header "Machine to install" "${labels[@]}")
  for index in "${!labels[@]}"; do
    if [[ "${labels[$index]}" == "$label" ]]; then
      matching_machine=$(echo "$matching_machines" | jq -c --argjson index "$index" '.[$index]')
    fi
  done
fi

echo "$matching_machine" | jq '{comment, vin, secret, "serial-number", sensors}' | sudo tee /blackbox/config/machine.json >/dev/null

matching_vin=$(echo "$matching_machine" | jq -r .vin)
if [[ -z "$(yq --arg vin "$matching_vin" ".[\$vin] // empty" "$URDF_DB")" ]]; then
  paner status fail "Vehicle ${matching_vin} not found in ${URDF_DB}"
  exit 0
fi
yq -Y --arg vin "$matching_vin" ".[\$vin]" "$URDF_DB" | sudo tee /blackbox/config/urdf-config.yaml >/dev/null
sudo rm -f /blackbox/config/sdf-urdf-config.yaml

paner status note "$(echo "$matching_machine" | jq -r .comment)"
