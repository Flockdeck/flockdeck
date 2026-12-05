// A remote device's side of a grant (ide/docs/channel.md 6.4): what it shows,
// and the passkey and identity signatures over the exact grant.
import type { GrantProof, Role } from "../../../../proto/ts/proto.ts";
import type { Transport } from "../transport.ts";
import type { Bytes, Secure } from "./secure.ts";
import { fromBase64url, toBase64url } from "./text.ts";
import type { Machine, Vault } from "./vault.ts";

export type GrantMethod = "devices.startPairing" | "devices.verify" | "devices.setRole";

/** The device a grant is about, as this page worked it out from its keys. */
export interface Target {
  id: string;
  code: string[];
  /** base64url, as devices.verify takes it. */
  fingerprint: string;
}

export interface Granting {
  target(transport: Transport, id: string): Promise<Target>;
  /** Asks the passkey and signs. role and target are left out for a link. */
  prove(transport: Transport, method: GrantMethod, role?: Role, target?: Target): Promise<GrantProof>;
}

type Credentials = Pick<CredentialsContainer, "get">;

const bytes = (text: string): Bytes => {
  const b = fromBase64url(text);
  if (!b) throw new Error("the machine's answer is not one this page reads");
  return b;
};

export function granting(
  secure: Secure,
  vault: Vault,
  machine: Machine,
  credentials: Credentials | undefined = globalThis.navigator?.credentials,
): Granting {
  return {
    async target(transport, id) {
      const k = await transport.call("devices.keys", { id });
      const keys = { mldsa: bytes(k.mldsa), ed25519: bytes(k.ed25519) };
      // Both are computed here from the keys, never taken as given.
      return { id, code: secure.safetyCode(machine.host, keys), fingerprint: toBase64url(secure.fingerprint(keys)) };
    },
    async prove(transport, method, role, target) {
      const challenge = await transport.call("devices.grantChallenge", {
        method,
        ...(target && { id: target.id }),
        ...(role && { role }),
      });
      const seed = await vault.open(machine.seed);
      const message = secure.grantMessage({
        host: bytes(machine.id),
        device: secure.publicKeys(seed, machine.edPublic).fingerprint,
        method,
        ...(target && { target: bytes(target.fingerprint) }),
        role: role ?? "",
        nonce: bytes(challenge.nonce),
      });
      const got = (await credentials?.get({
        publicKey: {
          challenge: await crypto.subtle.digest("SHA-384", message),
          allowCredentials: [{ type: "public-key", id: bytes(challenge.passkeyId) }],
          userVerification: "required",
          timeout: 60_000,
        },
      })) as PublicKeyCredential | null | undefined;
      if (!got) throw new Error("no passkey answered");
      const a = got.response as AuthenticatorAssertionResponse;
      const text = (b: ArrayBuffer) => toBase64url(new Uint8Array(b));
      return {
        nonce: challenge.nonce,
        authenticatorData: text(a.authenticatorData),
        clientDataJSON: text(a.clientDataJSON),
        signature: text(a.signature),
        mldsaSignature: toBase64url(secure.signGrant(seed, message)),
        ed25519Signature: text(await vault.sign(machine)(message)),
      };
    },
  };
}
