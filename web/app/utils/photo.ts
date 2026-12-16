// Fotos tiradas no celular podem ter 5–12 MB (e vir em HEIC no iPhone). Antes
// de enviar, a tela redesenha a foto num JPEG de até 1600 px: fica leve (uns
// 300 KB), sempre num formato que o servidor aceita, e sai na orientação certa.
export async function shrinkPhoto(file: File, maxSide = 1600, quality = 0.82): Promise<Blob> {
  const bitmap = await createImageBitmap(file, { imageOrientation: 'from-image' })
  const scale = Math.min(1, maxSide / Math.max(bitmap.width, bitmap.height))
  const w = Math.round(bitmap.width * scale)
  const h = Math.round(bitmap.height * scale)
  const canvas = document.createElement('canvas')
  canvas.width = w
  canvas.height = h
  canvas.getContext('2d')!.drawImage(bitmap, 0, 0, w, h)
  bitmap.close()
  return await new Promise<Blob>((resolve, reject) =>
    canvas.toBlob(b => (b ? resolve(b) : reject(new Error('não foi possível ler a foto'))), 'image/jpeg', quality))
}
