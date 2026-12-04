// Sensitive numbers in a message the user is about to send (19.58): Chinese
// ID card numbers (with the check digit verified), mainland mobile numbers
// and bank card numbers (Luhn check). The website asks before sending them
// to AI providers abroad; the user can turn this off in the settings.

export type SensitiveFound = {
  id: number;
  phone: number;
  card: number;
};

const idWeights = [7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2];
const idCheck = "10X98765432";

export function isChineseID(value: string): boolean {
  const v = value.toUpperCase();
  if (
    !/^[1-9]\d{5}(18|19|20)\d{2}(0[1-9]|1[0-2])(0[1-9]|[12]\d|3[01])\d{3}[\dX]$/.test(
      v,
    )
  )
    return false;
  let sum = 0;
  for (let i = 0; i < 17; i++) sum += Number(v[i]) * idWeights[i];
  return idCheck[sum % 11] === v[17];
}

export function passesLuhn(digits: string): boolean {
  let sum = 0;
  let double = false;
  for (let i = digits.length - 1; i >= 0; i--) {
    let d = Number(digits[i]);
    if (double) {
      d *= 2;
      if (d > 9) d -= 9;
    }
    sum += d;
    double = !double;
  }
  return sum % 10 === 0;
}

// each pattern starts with a group for the character before the number (no
// lookbehind: older phone browsers do not support it)
const idPattern = /(^|[^0-9A-Za-z])([1-9]\d{16}[\dXx])(?![0-9A-Za-z])/g;
const phonePattern =
  /(^|[^0-9])((?:\+?86[-\s]?)?1[3-9]\d[-\s]?\d{4}[-\s]?\d{4})(?![0-9])/g;
const cardPattern =
  /(^|[^0-9])([3-6]\d{3}(?:[-\s]?\d{4}){2,3}(?:[-\s]?\d{1,4})?)(?![0-9])/g;

function matches(pattern: RegExp, text: string): string[] {
  const out: string[] = [];
  pattern.lastIndex = 0;
  let m: RegExpExecArray | null;
  while ((m = pattern.exec(text)) !== null) {
    out.push(m[2]);
    // let the next match start right after this number
    pattern.lastIndex = m.index + m[1].length + m[2].length;
  }
  return out;
}

export function findSensitive(text: string): SensitiveFound {
  const found: SensitiveFound = { id: 0, phone: 0, card: 0 };
  if (!text || !/\d{11}|\d[-\s]?\d{3}[-\s]?\d{4}/.test(text)) return found;

  const ids = matches(idPattern, text).filter(isChineseID);
  found.id = ids.length;
  // ID numbers are taken out before looking for the other kinds
  let rest = text;
  for (const id of ids) rest = rest.split(id).join(" ");

  for (const raw of matches(cardPattern, rest)) {
    const digits = raw.replace(/[-\s]/g, "");
    if (digits.length >= 16 && digits.length <= 19 && passesLuhn(digits)) {
      found.card++;
      rest = rest.split(raw).join(" ");
    }
  }
  found.phone = matches(phonePattern, rest).length;
  return found;
}

export function hasSensitive(found: SensitiveFound): boolean {
  return found.id + found.phone + found.card > 0;
}
