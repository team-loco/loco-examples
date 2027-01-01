import type { Shipment, Status } from "./api.ts";

export interface Email {
  subject: string;
  text: string;
}

const sentences: Partial<Record<Status, (s: Shipment) => string>> = {
  booked: (s) => `${s.sender} is sending you a parcel from ${s.pickup.name} to ${s.dropoff.name}.`,
  picked_up: (s) => `${s.courier?.name} has your parcel and is on the way to ${s.dropoff.name}.`,
  delivered: (s) => `${s.courier?.name} delivered your parcel at ${s.dropoff.name}.`,
  cancelled: (s) => `${s.sender} cancelled the parcel before a courier took it.`,
};

const subjects: Partial<Record<Status, string>> = {
  booked: "A parcel is coming",
  picked_up: "Your parcel is on the way",
  delivered: "Your parcel has arrived",
  cancelled: "Your parcel was cancelled",
};

/** The email for the shipment's status, or null for a change the recipient need not know about. */
export function emailFor(shipment: Shipment): Email | null {
  const sentence = sentences[shipment.status];
  if (sentence === undefined) return null;
  return {
    subject: `${subjects[shipment.status]} (${shipment.id})`,
    text: `Hello ${shipment.recipient},\n\n${sentence(shipment)}\n\nTracking code: ${shipment.id}\n`,
  };
}
