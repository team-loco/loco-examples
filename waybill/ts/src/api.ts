// What the Go services answer. The types mirror go/internal/waybill/waybill.go; change both together.

export interface Place {
  id: string;
  name: string;
  x: number;
  y: number;
}

export type Status = "booked" | "assigned" | "picked_up" | "delivered" | "cancelled";

export interface Shipment {
  id: string;
  status: Status;
  service: "standard" | "express";
  sender: string;
  recipient: string;
  recipientEmail: string;
  pickup: Place;
  dropoff: Place;
  weightGrams: number;
  distanceKm: number;
  priceCents: number;
  courier: { id: string; name: string } | null;
  bookedAt: string;
  timeline?: { status: Status; at: string }[];
}

export interface ShipmentEvent {
  id: string;
  at: string;
  shipment: Shipment;
}

export interface Courier {
  id: string;
  name: string;
  vehicle: "bike" | "van";
  shipmentId: string | null;
  x: number;
  y: number;
}

/** An answer other than 2xx. */
export class ApiError extends Error {
  readonly status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

interface CallOptions {
  method?: "GET" | "POST" | "PUT";
  body?: unknown;
  headers?: Record<string, string>;
}

/** Sends JSON to another service and returns its JSON answer. */
export async function call<T>(url: string, { method = "GET", body, headers }: CallOptions = {}): Promise<T> {
  const response = await fetch(url, {
    method,
    headers: { "content-type": "application/json", ...headers },
    signal: AbortSignal.timeout(10_000),
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  });
  if (!response.ok) {
    const answer = (await response.json().catch(() => ({}))) as { error?: string };
    throw new ApiError(response.status, answer.error ?? `${new URL(url).host} answered ${response.status}`);
  }
  return (await response.json()) as T;
}
