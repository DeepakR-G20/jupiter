// Shared helpers for Jupiter k6 load tests.

import http from "k6/http";

export const BASE_URL = __ENV.BASE_URL || "http://localhost:8080";

// Authenticate and return a JWT token.
export function login(username, password) {
  const res = http.post(
    `${BASE_URL}/api/v1/auth/login`,
    JSON.stringify({ username, password }),
    { headers: { "Content-Type": "application/json" } }
  );
  if (res.status !== 200) {
    console.error(`Login failed: ${res.status} ${res.body}`);
    return "";
  }
  return JSON.parse(res.body).token;
}

// Return auth headers for a given token.
export function authHeaders(token) {
  return {
    headers: {
      "Content-Type": "application/json",
      Authorization: `Bearer ${token}`,
    },
  };
}

// Random element from an array.
export function randomItem(arr) {
  return arr[Math.floor(Math.random() * arr.length)];
}

// Random integer between min and max (inclusive).
export function randomInt(min, max) {
  return Math.floor(Math.random() * (max - min + 1)) + min;
}

// Random float with N decimal places.
export function randomFloat(min, max, decimals = 2) {
  const val = Math.random() * (max - min) + min;
  return parseFloat(val.toFixed(decimals));
}

// Generate a random trade payload.
export function generateTrade(instrumentIds, bookIds) {
  const directions = ["DIRECTION_BUY", "DIRECTION_SELL"];
  return {
    instrument_id: randomItem(instrumentIds),
    book_id: randomItem(bookIds),
    direction: randomItem(directions),
    quantity: randomFloat(0.1, 100, 4).toString(),
    price: randomFloat(100, 70000, 2).toString(),
    counterparty: randomItem(["citadel", "jump", "jane_street", "virtu", "tower"]),
    venue: randomItem(["deribit", "binance", "okx", "otc"]),
  };
}

// Standard thresholds used across tests.
export const standardThresholds = {
  http_req_duration: ["p(95)<500", "p(99)<1000"],
  http_req_failed: ["rate<0.01"],
};
