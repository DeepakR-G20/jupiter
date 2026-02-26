// WebSocket stress test — concurrent connections with subscription churn.

import ws from "k6/ws";
import { check, sleep } from "k6";
import { Counter, Trend } from "k6/metrics";
import { BASE_URL, login } from "./helpers.js";

const wsMessagesReceived = new Counter("ws_messages_received");
const wsConnectionDuration = new Trend("ws_connection_duration_ms");

const WS_URL = (__ENV.WS_URL || BASE_URL).replace(/^http/, "ws") + "/ws";

export const options = {
  scenarios: {
    steady_connections: {
      executor: "ramping-vus",
      startVUs: 5,
      stages: [
        { duration: "20s", target: 25 },
        { duration: "1m", target: 50 },
        { duration: "1m", target: 50 },
        { duration: "20s", target: 0 },
      ],
      exec: "steadyConnection",
    },
    rapid_reconnect: {
      executor: "constant-vus",
      vus: 5,
      duration: "2m20s",
      exec: "rapidReconnect",
    },
  },
  thresholds: {
    ws_messages_received: ["count>0"],
  },
};

export function setup() {
  const token = login("trader1", "trader123");
  if (!token) throw new Error("Failed to authenticate");
  return { token };
}

export function steadyConnection(data) {
  const url = `${WS_URL}?token=${data.token}`;
  const start = Date.now();

  const res = ws.connect(url, {}, function (socket) {
    socket.on("open", () => {
      // Subscribe to various channels.
      socket.send(
        JSON.stringify({ action: "subscribe", channel: "trades" })
      );
      socket.send(
        JSON.stringify({ action: "subscribe", channel: "positions" })
      );
      socket.send(
        JSON.stringify({ action: "subscribe", channel: "risk.greeks" })
      );
      socket.send(
        JSON.stringify({ action: "subscribe", channel: "risk.pnl" })
      );
    });

    socket.on("message", (msg) => {
      wsMessagesReceived.add(1);
    });

    socket.on("error", (e) => {
      console.error(`WS error VU ${__VU}: ${e.error()}`);
    });

    // Stay connected for 10-30 seconds.
    const duration = 10 + Math.random() * 20;
    socket.setTimeout(() => {
      // Unsubscribe before closing.
      socket.send(
        JSON.stringify({ action: "unsubscribe", channel: "trades" })
      );
      socket.send(
        JSON.stringify({ action: "unsubscribe", channel: "positions" })
      );
      socket.close();
    }, duration * 1000);
  });

  wsConnectionDuration.add(Date.now() - start);
  check(res, { "ws connected": (r) => r && r.status === 101 });
}

export function rapidReconnect(data) {
  const url = `${WS_URL}?token=${data.token}`;

  // Connect, subscribe, wait briefly, disconnect, repeat.
  const res = ws.connect(url, {}, function (socket) {
    socket.on("open", () => {
      socket.send(
        JSON.stringify({ action: "subscribe", channel: "trades" })
      );
    });

    socket.on("message", () => {
      wsMessagesReceived.add(1);
    });

    socket.setTimeout(() => {
      socket.close();
    }, 2000);
  });

  check(res, { "rapid ws connected": (r) => r && r.status === 101 });
  sleep(0.5);
}
