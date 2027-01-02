import * as React from "react"
import { cn } from "cn"
import { ScrollArea as ScrollAreaPrimitive } from "radix-ui"

/** 全站唯一的滚动条：轨道透明，滑块离边 1px，默认粗 5px，悬停或拖动时 7px。两端让出 22px，与最大的容器圆角（内容面板）一致。 */
function ScrollArea({
  className,
  children,
  viewportRef,
  ...props
}: React.ComponentProps<typeof ScrollAreaPrimitive.Root> & { viewportRef?: React.Ref<HTMLDivElement> }) {
  return (
    <ScrollAreaPrimitive.Root
      data-slot="scroll-area"
      className={cn("relative", className)}
      {...props}
    >
      {/* Radix 的内容层是 display: table，会被长文本撑宽，使截断失效。 */}
      <ScrollAreaPrimitive.Viewport
        ref={viewportRef}
        data-slot="scroll-area-viewport"
        className="size-full rounded-[inherit] outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50 [&>div]:block!"
      >
        {children}
      </ScrollAreaPrimitive.Viewport>
      <ScrollAreaPrimitive.ScrollAreaScrollbar
        data-slot="scroll-area-scrollbar"
        orientation="vertical"
        className="group/scrollbar flex h-full w-4 touch-none justify-end py-[22px] pr-px select-none"
      >
        {/* Radix 在滑块上写了行内宽度，粗细只能由 flex-basis 控制。 */}
        <ScrollAreaPrimitive.ScrollAreaThumb
          data-slot="scroll-area-thumb"
          className="shrink-0 grow-0 basis-[5px] rounded-full bg-foreground/20 transition-[flex-basis,background-color] group-hover/scrollbar:basis-[7px] group-hover/scrollbar:bg-foreground/30 group-active/scrollbar:basis-[7px] group-active/scrollbar:bg-foreground/30"
        />
      </ScrollAreaPrimitive.ScrollAreaScrollbar>
    </ScrollAreaPrimitive.Root>
  )
}

export { ScrollArea }
