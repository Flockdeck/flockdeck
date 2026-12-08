// The passkey enrolled at pairing (section 5.2 step 6). Grants only arrive in
// milestone 2, and a passkey cannot be added later, so one is made whenever
// the browser can. Without one the device pairs and cannot grant.
import { toBase64url } from "../net/remote/text.ts";

export interface Passkey {
  id: string;
  /** SubjectPublicKeyInfo of an ES256 or RS256 key. */
  publicKey: string;
}

export async function enrolPasskey(
  deviceName: string,
  credentials: Pick<CredentialsContainer, "create"> | undefined = globalThis.navigator?.credentials,
): Promise<Passkey | undefined> {
  try {
    const made = (await credentials?.create({
      publicKey: {
        rp: { name: "Flockdeck" }, // the id is this page's own origin, never a value from the connection
        user: { id: crypto.getRandomValues(new Uint8Array(16)), name: deviceName, displayName: deviceName },
        challenge: crypto.getRandomValues(new Uint8Array(32)),
        // ES256 first. Some Windows Hello authenticators offer only RS256.
        pubKeyCredParams: [
          { type: "public-key", alg: -7 },
          { type: "public-key", alg: -257 },
        ],
        authenticatorSelection: { userVerification: "required", residentKey: "discouraged" },
        attestation: "none",
        timeout: 60_000,
      },
    })) as PublicKeyCredential | null | undefined;
    if (!made) return undefined;
    const key = (made.response as AuthenticatorAttestationResponse).getPublicKey();
    if (!key) return undefined;
    return { id: toBase64url(new Uint8Array(made.rawId)), publicKey: toBase64url(new Uint8Array(key)) };
  } catch {
    return undefined; // refused, cancelled or not possible here
  }
}
