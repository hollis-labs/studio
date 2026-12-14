# Try a design session in Studio

Sign in and open **Game Design** from Studio’s menu or command palette. Use it to
connect a room, a district and a page, then share a player handout.

**Export before closing or refreshing.** Working copies live in the window. Saving a place,
cloning a layout or keeping a take leaves it in memory. These drafts stay separate from
Studio’s media projects and live games.

## Try one change with the agent

1. In **Game Design**, choose **Room** and a furnished template. **Clone** the layout
   so you can compare it with the original.
2. In **Explore**, drag a piece to a clear spot. Try **Undo** and **Redo**. If an embedded
   agent is available, open it from the room and ask “Add a stool away from the entrance.”
   A successful Explore edit appears on the canvas and can be undone.
3. Select an unlocked piece, switch to **Refine** and ask “Suggest a different position
   for this piece.” Compare the preview with the original. **Dismiss** leaves the original
   in place. **Apply** accepts the change in this window. If the selection changed while
   the agent worked, check the canvas and ask again with the intended piece selected.
4. Choose **Export → Export JSON**. From **New**, use **Open** to check the downloaded
   layout. Confirm that your edit survived. Room validation protects the entrance aisle
   and checks for overlap. It does not simulate movement through the whole room.

## Move between views in chat

Ask “Show me the district without making changes.” Then ask “Go back to the room
and add a stool away from the door.” In **Explore**, check the new furnishing
and try **Undo**. In **Refine**, ask the agent to select an existing furnishing
and suggest a change. Finish reviewing the preview before switching views.

## Make a handout

In **Game Design**, choose **District** and a layout. Try **Walkthrough**, then open
**Place**. Check the interior revision, write a public description and put a harmless
test phrase in the private hook. Choose **Save place**.

| Goal | Choose in Place | Check |
| --- | --- | --- |
| Keep editing | **Review link → Export linked draft** | Use **Reopen linked draft** in Place to restore the map, room and page together. A district export alone omits the room and page. |
| Share a review subset | **Selective export** | Copy dependencies or supply the exact linked draft needed for reuse. **Reopen selection** is for inspection. Keep the review file and its message private. |
| Show players | **Player view → Download handout** or **Player JSON** | Open the result. The private hook and briefing location should be absent. Read the public text for accidental disclosures before sharing. |
