import { z } from 'zod';

const geometrySchema = z.object({ x: z.number().int(), y: z.number().int(), cx: z.number().int().positive(), cy: z.number().int().positive() });
const textStyleSchema = z.object({ size: z.number().int().min(6).max(72), bold: z.boolean(), italic: z.boolean() });
export type TextStyle = z.infer<typeof textStyleSchema>;
const authoringSchema = z.object({
  kind: z.enum(['textBox', 'rectangle', 'ellipse', 'picture']),
  delete: z.boolean(),
  forward: z.boolean(),
  back: z.boolean(),
  style: textStyleSchema.optional(),
});
const previewSchema = z.discriminatedUnion('kind', [
  z.object({ kind: z.literal('picture') }),
  z.object({ kind: z.enum(['textBox', 'rectangle', 'ellipse']), run: z.number().int().positive(), text: textStyleSchema }),
]);
export const objectSchema = z.object({ id: z.number().int().positive(), name: z.string(), kind: z.enum(['shape', 'picture']), geometry: geometrySchema, aspectLocked: z.boolean(), authoring: authoringSchema.optional(), preview: previewSchema.optional() });
export type Geometry = z.infer<typeof geometrySchema>;
export type SlideObject = z.infer<typeof objectSchema>;
