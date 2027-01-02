/** 內容一不一樣，不管是不是同一個物件。 */
export const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)
