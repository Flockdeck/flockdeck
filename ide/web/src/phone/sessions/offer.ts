// Whether the sessions list still offers to notify this phone: kept apart from
// the offer, whose code loads only when it shows.
import { readStrings, type Storage } from "../../app/storage.ts";

/** The machines whose offer was put off here, by id. */
const offerKey = "flockdeck.pushOffer";

/** The offer was put off for the machine on this phone. */
export const offerPutOff = (storage: Storage, machine: string) => readStrings(storage, offerKey).includes(machine);

export const putOffOffer = (storage: Storage, machine: string) => storage.setItem(offerKey, JSON.stringify([...readStrings(storage, offerKey), machine]));
