/** 清空的數字欄位換成 -1，後端才會說要填。照原樣送的話會變成 0，也就是不刪除。 */
export const sendable = <T extends object>(settings: T): T => Object.fromEntries(Object.entries(settings).map(([key, value]) => [key, Number.isNaN(value) ? -1 : value])) as T
