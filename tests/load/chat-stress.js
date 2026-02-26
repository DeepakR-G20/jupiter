// Chat pricing stress test — NLP parse + price via Claude API.

import http from "k6/http";
import { check, sleep } from "k6";
import {
  BASE_URL,
  login,
  authHeaders,
  randomItem,
  standardThresholds,
} from "./helpers.js";

export const options = {
  scenarios: {
    chat_pricing: {
      executor: "ramping-arrival-rate",
      startRate: 1,
      timeUnit: "1s",
      preAllocatedVUs: 20,
      maxVUs: 50,
      stages: [
        { duration: "20s", target: 5 },
        { duration: "1m", target: 10 },
        { duration: "1m", target: 10 },
        { duration: "20s", target: 0 },
      ],
      exec: "chatPrice",
    },
    parse_only: {
      executor: "constant-vus",
      vus: 3,
      duration: "2m20s",
      exec: "parseOnly",
    },
  },
  thresholds: {
    ...standardThresholds,
    // Claude API calls can be slow — set generous p95.
    "http_req_duration{scenario:chat_pricing}": ["p(95)<10000"],
    "http_req_duration{scenario:parse_only}": ["p(95)<8000"],
  },
};

const chatPricingPrompts = [
  "6m BTC 68k call in 10 BTC",
  "price a 3 month ETH 3500 put for 50 contracts",
  "buy 5 BTC 80000 call expiring in 1 month",
  "sell 2 BTC 60000 put 12M",
  "ETH 4000 call June 2025 100 lots",
  "what's a BTC 75k straddle worth in 2 BTC?",
  "3M BTC 70k-80k call spread 10 BTC",
  "price 25 delta BTC put 6 months out",
  "quick price on 1M ETH 3000 put 20 contracts",
  "BTC 90k call Dec 2025 5 BTC using SABR model",
];

const parseOnlyPrompts = [
  "buy 10 BTC calls at 70000 strike 3 months",
  "sell ETH put 3500 strike 6M expiry 50 lots",
  "price 1 year BTC 100k call",
  "I want to buy a BTC 65k put expiring next month for 3 coins",
];

export function setup() {
  const token = login("trader1", "trader123");
  if (!token) throw new Error("Failed to authenticate");
  return { token };
}

export function chatPrice(data) {
  const params = authHeaders(data.token);
  const prompt = randomItem(chatPricingPrompts);

  const res = http.post(
    `${BASE_URL}/api/v1/chat/price`,
    JSON.stringify({
      message: prompt,
      session_id: `load-test-${__VU}-${__ITER}`,
    }),
    params
  );
  check(res, {
    "chat price responded": (r) => r.status === 200,
    "has pricing result": (r) => {
      if (r.status !== 200) return false;
      const body = JSON.parse(r.body);
      return body.pricing_result !== undefined || body.result !== undefined;
    },
  });
  // No explicit sleep — arrival rate controls pacing.
}

export function parseOnly(data) {
  const params = authHeaders(data.token);
  const prompt = randomItem(parseOnlyPrompts);

  const res = http.post(
    `${BASE_URL}/api/v1/chat/parse`,
    JSON.stringify({ message: prompt }),
    params
  );
  check(res, {
    "parse responded": (r) => r.status === 200,
    "has parsed instrument": (r) => {
      if (r.status !== 200) return false;
      const body = JSON.parse(r.body);
      return body.instrument !== undefined || body.parsed !== undefined;
    },
  });
  sleep(1);
}
