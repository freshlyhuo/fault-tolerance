#!/bin/sh
set -e

SCENARIO=s-001
if [ "$1" != "" ]; then
  SCENARIO="$1"
fi

if [ "$APP_DIR" = "" ]; then
  APP_DIR=/apps/fault_tolerance
fi
if [ "$PUBSUB_ADDR" = "" ]; then
  PUBSUB_ADDR=127.0.0.1:6551
fi
if [ "$PUBSUB_URL" = "" ]; then
  PUBSUB_URL=/hardware/metrics
fi
if [ "$PUBLISH_INTERVAL" = "" ]; then
  PUBLISH_INTERVAL=2s
fi
if [ "$BOARD_SAMPLING_CONFIG" = "" ]; then
  BOARD_SAMPLING_CONFIG=./docs/sampling.md
fi
if [ "$FR_REPAIR_CONTAINER_ADDR" = "" ]; then
  FR_REPAIR_CONTAINER_ADDR=127.0.0.1:4551
fi
if [ "$EXIT_AFTER_DIAGNOSES" = "" ]; then
  EXIT_AFTER_DIAGNOSES=1
fi
RECOVERY_DRAIN_TIMEOUT_CONFIGURED=1
if [ "$RECOVERY_DRAIN_TIMEOUT" = "" ]; then
  RECOVERY_DRAIN_TIMEOUT=45s
  RECOVERY_DRAIN_TIMEOUT_CONFIGURED=0
fi
TEST_TIMEOUT_CONFIGURED=1
if [ "$TEST_TIMEOUT" = "" ]; then
  TEST_TIMEOUT=120s
  TEST_TIMEOUT_CONFIGURED=0
fi
if [ "$BOARD_TEST_RUNS" = "" ]; then
  BOARD_TEST_RUNS=3
fi
if [ "$LOG_DIR" = "" ]; then
  LOG_DIR=$APP_DIR/logs
fi
if [ "$HM_THRESHOLD_CONFIG" = "" ]; then
  HM_THRESHOLD_CONFIG=./thresholds.json
fi

case "$SCENARIO" in
  s-005|s005|s-006|s006|s-007|s007|s-008|s008|s-009|s009|s-010|s010)
    if [ "$TEST_TIMEOUT_CONFIGURED" = "0" ]; then
      TEST_TIMEOUT=240s
    fi
    if [ "$RECOVERY_DRAIN_TIMEOUT_CONFIGURED" = "0" ]; then
      RECOVERY_DRAIN_TIMEOUT=90s
    fi
    ;;
esac

REPAIR_ADDR="$FR_REPAIR_CONTAINER_ADDR"

cd "$APP_DIR"
mkdir -p "$LOG_DIR"

case "$BOARD_TEST_RUNS" in
  ''|*[!0-9]*)
    echo "[board-test] invalid BOARD_TEST_RUNS=$BOARD_TEST_RUNS" 1>&2
    exit 2
    ;;
esac
if [ "$BOARD_TEST_RUNS" -lt 1 ]; then
  echo "[board-test] BOARD_TEST_RUNS must be >= 1" 1>&2
  exit 2
fi

export FR_REPAIR_CONTAINER_ADDR="$REPAIR_ADDR"
export HM_THRESHOLD_CONFIG

PUBLISHER_PID=
LAST_DURATION_MS=
LAST_ACCURACY_CORRECT=
LAST_ACCURACY_TOTAL=

cleanup() {
  if [ "$PUBLISHER_PID" != "" ]; then
    kill "$PUBLISHER_PID" 2>/dev/null || true
    wait "$PUBLISHER_PID" 2>/dev/null || true
    PUBLISHER_PID=
  fi
}
trap cleanup EXIT INT TERM

echo "[board-test] app_dir=$APP_DIR"
echo "[board-test] scenario=$SCENARIO"
echo "[board-test] runs=$BOARD_TEST_RUNS"
echo "[board-test] pubsub=$PUBSUB_ADDR$PUBSUB_URL repair=$REPAIR_ADDR"
echo "[board-test] thresholds=$HM_THRESHOLD_CONFIG"
echo "[board-test] sampling=$BOARD_SAMPLING_CONFIG"
echo "[board-test] timeout=$TEST_TIMEOUT recovery_drain_timeout=$RECOVERY_DRAIN_TIMEOUT"

extract_e2e_duration_ms() {
  awk '
    /\[perf\]\[e2e_recovery_time\]/ {
      for (i = 1; i <= NF; i++) {
        if ($i ~ /^duration_ms=[0-9]+$/) {
          split($i, a, "=")
          value = a[2]
        }
      }
    }
    END {
      if (value != "") {
        print value
      }
    }
  ' "$1"
}

extract_diagnosis_accuracy() {
  awk '
    /\[perf\]\[diagnosis_accuracy\]/ {
      correct = ""
      total = ""
      for (i = 1; i <= NF; i++) {
        if ($i ~ /^correct=[0-9]+$/) {
          split($i, a, "=")
          correct = a[2]
        }
        if ($i ~ /^total=[0-9]+$/) {
          split($i, a, "=")
          total = a[2]
        }
      }
      if (correct != "" && total != "") {
        value = correct "/" total
      }
    }
    END {
      if (value != "") {
        print value
      }
    }
  ' "$1"
}

run_once() {
  RUN_NO="$1"
  PUBLISHER_LOG="$LOG_DIR/board-publisher-$SCENARIO-run$RUN_NO.log"
  INTEGRATION_LOG="$LOG_DIR/integration-$SCENARIO-run$RUN_NO.log"
  LAST_DURATION_MS=
  LAST_ACCURACY_CORRECT=
  LAST_ACCURACY_TOTAL=

  echo "[board-test] run=$RUN_NO publisher_log=$PUBLISHER_LOG"
  echo "[board-test] run=$RUN_NO integration_log=$INTEGRATION_LOG"

  ./board-hardware-pubsub-sylixos \
    -addr "$PUBSUB_ADDR" \
    -url "$PUBSUB_URL" \
    -interval "$PUBLISH_INTERVAL" \
    -sampling-config "$BOARD_SAMPLING_CONFIG" \
    -scenario "$SCENARIO" \
    -warmup-count 3 \
    -repeat=true \
    >"$PUBLISHER_LOG" 2>&1 &
  PUBLISHER_PID=$!

  sleep 1

  set +e
  ./integration-health-diagnosis-pubsub-sylixos \
    -hardware-pubsub-addr "$PUBSUB_ADDR" \
    -hardware-pubsub-url "$PUBSUB_URL" \
    -diagnosis-config ./fault-diagnosis/configs/fault_trees_multi_template.json \
    -recovery-plan-config ./fault-recovery/configs/recovery_plan_mapping_template.json \
    -scenario "$SCENARIO" \
    -exit-after-diagnoses "$EXIT_AFTER_DIAGNOSES" \
    -recovery-drain-timeout "$RECOVERY_DRAIN_TIMEOUT" \
    -timeout "$TEST_TIMEOUT" \
    >"$INTEGRATION_LOG" 2>&1
  INTEGRATION_STATUS=$?
  set -e

  cat "$INTEGRATION_LOG"
  cleanup

  if [ "$INTEGRATION_STATUS" -ne 0 ]; then
    echo "[board-test] run=$RUN_NO failed status=$INTEGRATION_STATUS" 1>&2
    exit "$INTEGRATION_STATUS"
  fi

  LAST_DURATION_MS=$(extract_e2e_duration_ms "$INTEGRATION_LOG")
  if [ "$LAST_DURATION_MS" = "" ]; then
    echo "[board-test] run=$RUN_NO missing e2e duration in $INTEGRATION_LOG" 1>&2
    exit 3
  fi
  echo "[board-test] run=$RUN_NO e2e_recovery_time_ms=$LAST_DURATION_MS"

  ACCURACY=$(extract_diagnosis_accuracy "$INTEGRATION_LOG")
  if [ "$ACCURACY" != "" ]; then
    LAST_ACCURACY_CORRECT=${ACCURACY%/*}
    LAST_ACCURACY_TOTAL=${ACCURACY#*/}
    RUN_ACCURACY_PERCENT=$(awk -v correct="$LAST_ACCURACY_CORRECT" -v total="$LAST_ACCURACY_TOTAL" 'BEGIN { if (total > 0) printf "%.2f", correct * 100 / total; else printf "NA" }')
    echo "[board-test] run=$RUN_NO diagnosis_accuracy=$LAST_ACCURACY_CORRECT/$LAST_ACCURACY_TOTAL $RUN_ACCURACY_PERCENT%"
  fi
}

TOTAL_DURATION_MS=0
TOTAL_ACCURACY_CORRECT=0
TOTAL_ACCURACY_DIAGNOSES=0
DURATION_FORMULA=
RUN_INDEX=1
while [ "$RUN_INDEX" -le "$BOARD_TEST_RUNS" ]; do
  run_once "$RUN_INDEX"
  TOTAL_DURATION_MS=$((TOTAL_DURATION_MS + LAST_DURATION_MS))
  if [ "$DURATION_FORMULA" = "" ]; then
    DURATION_FORMULA="$LAST_DURATION_MS"
  else
    DURATION_FORMULA="$DURATION_FORMULA+$LAST_DURATION_MS"
  fi
  if [ "$LAST_ACCURACY_TOTAL" != "" ]; then
    TOTAL_ACCURACY_CORRECT=$((TOTAL_ACCURACY_CORRECT + LAST_ACCURACY_CORRECT))
    TOTAL_ACCURACY_DIAGNOSES=$((TOTAL_ACCURACY_DIAGNOSES + LAST_ACCURACY_TOTAL))
  fi
  RUN_INDEX=$((RUN_INDEX + 1))
done

AVG_DURATION_MS=$(awk -v total="$TOTAL_DURATION_MS" -v count="$BOARD_TEST_RUNS" 'BEGIN { printf "%.2f", total / count }')
echo "[board-test] completed scenario=$SCENARIO runs=$BOARD_TEST_RUNS"
echo "[board-test] e2e_recovery_time_avg_calc=($DURATION_FORMULA)/$BOARD_TEST_RUNS=$AVG_DURATION_MS ms"
echo "[board-test] e2e_recovery_time_avg_ms=$AVG_DURATION_MS"
if [ "$TOTAL_ACCURACY_DIAGNOSES" -gt 0 ]; then
  ACCURACY_PERCENT=$(awk -v correct="$TOTAL_ACCURACY_CORRECT" -v total="$TOTAL_ACCURACY_DIAGNOSES" 'BEGIN { printf "%.2f", correct * 100 / total }')
  echo "[board-test] diagnosis_accuracy_total=$TOTAL_ACCURACY_CORRECT/$TOTAL_ACCURACY_DIAGNOSES"
  echo "[board-test] diagnosis_accuracy=$ACCURACY_PERCENT%"
else
  echo "[board-test] diagnosis_accuracy=NA"
fi
