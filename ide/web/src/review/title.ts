// The review tab's title, apart from the review's model, which loads with the review.
/** Review's tab, named as the pane and every link to it are. */
export const reviewTitle = (checkout: string) => (checkout ? `Review: ${checkout.replaceAll("\\", "/").split("/").filter(Boolean).pop()}` : "Review");
