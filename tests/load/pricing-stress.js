// Pricing stress test — concurrent risk pricing requests.

import http from "k6/http";
import { check, sleep } from "k6";
import {
  BASE_URL,
  login,
  authHeaders,
  randomItem,
  randomFloat,
  standardThresholds,
} from "./helpers.js";

export const options = {
  scenarios: {
    single_price: {
      executor: "ramping-vus",
      startVUs: 2,
      stages: [
        { duration: "20s", target: 10 },
        { duration: "1m", target: 30 },
        { duration: "1m", target: 30 },
        { duration: "20s", target: 0 },
      ],
      exec: "priceSingle",
    },
    greeks_readers: {
      executor: "constant-vus",
      vus: 5,
      duration: "2m20s",
      exec: "readGreeks",
    },
    stress_test: {
      executor: "per-vu-iterations",
      vus: 3,
      iterations: 10,
      exec: "stressTest",
    },
  },
  thresholds: {
    ...standardThresholds,
    "http_req_duration{scenario:single_price}": ["p(95)<2000"],
  },
};

const pricingRequests = [
  {
    underlying: "BTC",
    instrument_type: "option",
    option_type: "call",
    strike: 70000,
    expiry_tenor: "3M",
    quantity: 1,
  },
  {
    underlying: "ETH",
    instrument_type: "option",
    option_type: "put",
    strike: 3500,
    expiry_tenor: "6M",
    quantity: 10,
  },
  {
    underlying: "BTC",
    instrument_type: "option",
    option_type: "call",
    strike: 80000,
    expiry_tenor: "1M",
    quantity: 5,
  },
  {
    underlying: "BTC",
    instrument_type: "option",
    option_type: "put",
    strike: 60000,
    expiry_tenor: "12M",
    quantity: 2,
  },
  {
    underlying: "ETH",
    instrument_type: "option",
    option_type: "call",
    strike: 4000,
    expiry_tenor: "2M",
    quantity: 50,
  },
];

const bookIds = [
  "00000000-0000-0000-0000-000000000001",
  "00000000-0000-0000-0000-000000000002",
];

export function setup() {
  const token = login("trader1", "trader123");
  if (!token) throw new Error("Failed to authenticate");
  return { token };
}

export function priceSingle(data) {
  const params = authHeaders(data.token);
  const req = randomItem(pricingRequests);

  // Randomize the strike slightly for variety.
  const payload = {
    ...req,
    strike: req.strike * randomFloat(0.9, 1.1, 4),
    model: randomItem(["black_scholes", "sabr"]),
  };

  const res = http.post(
    `${BASE_URL}/api/v1/risk/price`,
    JSON.stringify(payload),
    params
  );
  check(res, {
    "price 200": (r) => r.status === 200,
    "has price": (r) => {
      if (r.status !== 200) return false;
      const body = JSON.parse(r.body);
      return body.price !== undefined;
    },
  });
  sleep(0.2);
}

export function readGreeks(data) {
  const params = authHeaders(data.token);
  const bookId = randomItem(bookIds);

  const greeksRes = http.get(
    `${BASE_URL}/api/v1/risk/greeks/${bookId}`,
    params
  );
  check(greeksRes, { "greeks 200": (r) => r.status === 200 });

  const pnlRes = http.get(
    `${BASE_URL}/api/v1/risk/pnl/${bookId}`,
    params
  );
  check(pnlRes, { "pnl 200": (r) => r.status === 200 });

  sleep(1);
}

export function stressTest(data) {
  const params = authHeaders(data.token);
  const scenarios = [
    { name: "btc_crash", underlying: "BTC", spot_shift: -0.3, vol_shift: 0.5 },
    { name: "eth_rally", underlying: "ETH", spot_shift: 0.2, vol_shift: -0.1 },
    { name: "vol_spike", underlying: "BTC", spot_shift: 0, vol_shift: 1.0 },
  ];

  const scenario = randomItem(scenarios);
  const res = http.post(
    `${BASE_URL}/api/v1/risk/stress`,
    JSON.stringify(scenario),
    params
  );
  check(res, { "stress test 200": (r) => r.status === 200 });
  sleep(0.5);
}
